package analyzer

import (
	"errors"
	"fmt"
	pathpkg "path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mdeaupu/gitveyra/internal/models"
)

const (
	defaultTop = 5
	minTop     = 1
	maxTop     = 100

	maxRecentCommits = 10

	dailyMaxDays  = 31
	weeklyMaxDays = 180
	maxLastDays   = 106751

	hoursPerDay = 24
	daysPerWeek = 7
)

var ErrInvalidOptions = errors.New("opsi analisis tidak valid")

var lastPattern = regexp.MustCompile(`^[0-9]+d$`)

// ValidationError menandai kesalahan validasi pada Options. Semua nilai
// kesalahan validasi dapat diperiksa dengan errors.Is(err, ErrInvalidOptions).
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	if e.Field == "" {
		return fmt.Sprintf("%s: %s", ErrInvalidOptions, e.Message)
	}
	return fmt.Sprintf("%s: %s: %s", ErrInvalidOptions, e.Field, e.Message)
}

func (e *ValidationError) Unwrap() error {
	return ErrInvalidOptions
}

type Options struct {
	Since    string
	Until    string
	Last     string
	Author   string
	Path     string
	NoMerges bool
	NumStat  bool
	Top      int
	Location *time.Location
	Now      time.Time
}

type authorKey struct {
	name  string
	email string
}

func Analyze(repo models.RepoInfo, commits []models.CommitRecord, opts Options) (models.ActivitySummary, error) {
	top, err := validateTop(opts.Top)
	if err != nil {
		return models.ActivitySummary{}, err
	}

	loc := opts.Location
	if loc == nil {
		loc = time.Local
	}

	generatedAt := opts.Now
	if generatedAt.IsZero() {
		generatedAt = time.Now().In(loc)
	}

	since, sinceSet, until, untilSet, err := resolveFilterWithLast(opts.Since, opts.Until, opts.Last, loc, generatedAt)
	if err != nil {
		return models.ActivitySummary{}, err
	}

	summary := models.ActivitySummary{
		Repo:                  repo,
		SinceInput:            opts.Since,
		UntilInput:            opts.Until,
		LastInput:             opts.Last,
		AuthorFilter:          opts.Author,
		PathFilter:            opts.Path,
		NoMerges:              opts.NoMerges,
		NumStat:               opts.NumStat,
		Authors:               make([]models.AuthorActivity, 0),
		TopFiles:              make([]models.FileChangeFrequency, 0),
		ExtensionDistribution: make([]models.ExtensionStat, 0),
		RecentCommits:         make([]models.CommitSummary, 0),
		GeneratedAt:           generatedAt,
	}
	if sinceSet {
		t := since
		summary.Since = &t
	}
	if untilSet {
		t := until
		summary.Until = &t
	}

	authorCounts := make(map[authorKey]int)
	fileCounts := make(map[string]int)

	var latest models.CommitRecord
	latestSet := false

	recent := make([]models.CommitSummary, 0)
	filteredDates := make([]time.Time, 0, len(commits))

	bucketCounts := make(map[string]int)
	hourCounts := make([]int, hoursPerDay)
	dayCounts := make([]int, daysPerWeek)

	extCommitCounts := make(map[string]int)
	extFiles := make(map[string]map[string]struct{})

	var minCommitDate, maxCommitDate time.Time
	minMaxSet := false

	for _, commit := range commits {
		if sinceSet && commit.Date.Before(since) {
			continue
		}
		if untilSet && !commit.Date.Before(until) {
			continue
		}
		if opts.NoMerges && commit.IsMerge {
			continue
		}
		if opts.Author != "" &&
			!strings.Contains(commit.Author, opts.Author) &&
			!strings.Contains(commit.Email, opts.Author) {
			continue
		}

		summary.TotalCommits++
		key := authorKey{name: commit.Author, email: commit.Email}
		authorCounts[key]++

		linesAdded, linesDeleted := 0, 0
		if opts.NumStat && !commit.IsMerge {
			linesAdded = commit.LinesAdded
			linesDeleted = commit.LinesDeleted
			summary.LinesAdded += linesAdded
			summary.LinesDeleted += linesDeleted
		}

		fileCount := 0
		if !commit.IsMerge {
			fileCount = len(commit.Files)
			seen := make(map[string]struct{}, len(commit.Files))
			seenExt := make(map[string]struct{})
			for _, path := range commit.Files {
				if _, ok := seen[path]; ok {
					continue
				}
				seen[path] = struct{}{}
				fileCounts[path]++

				ext := extensionFor(path)
				if _, ok := seenExt[ext]; !ok {
					seenExt[ext] = struct{}{}
					extCommitCounts[ext]++
				}
				files, ok := extFiles[ext]
				if !ok {
					files = make(map[string]struct{})
					extFiles[ext] = files
				}
				files[path] = struct{}{}
			}
		}

		recent = append(recent, models.CommitSummary{
			Hash:         commit.Hash,
			ShortHash:    shortHash(commit.Hash),
			Author:       commit.Author,
			Email:        commit.Email,
			Date:         commit.Date,
			Subject:      commit.Subject,
			IsMerge:      commit.IsMerge,
			FileCount:    fileCount,
			LinesAdded:   linesAdded,
			LinesDeleted: linesDeleted,
		})

		hourCounts[commit.Date.Hour()]++
		dayCounts[isoWeekdayIndex(commit.Date.Weekday())]++
		filteredDates = append(filteredDates, commit.Date)

		if !minMaxSet || commit.Date.Before(minCommitDate) {
			minCommitDate = commit.Date
		}
		if !minMaxSet || commit.Date.After(maxCommitDate) {
			maxCommitDate = commit.Date
		}
		minMaxSet = true

		if !latestSet ||
			commit.Date.After(latest.Date) ||
			(commit.Date.Equal(latest.Date) && commit.Hash < latest.Hash) {
			latest = commit
			if commit.Files != nil {
				latest.Files = make([]string, len(commit.Files))
				copy(latest.Files, commit.Files)
			}
			latestSet = true
		}
	}
	if latestSet {
		summary.LatestCommit = &latest
	}

	granularity := timelineGranularity(since, sinceSet, until, untilSet, minCommitDate, maxCommitDate, minMaxSet)
	for _, date := range filteredDates {
		bucketCounts[timelinePeriod(granularity, date)]++
	}

	authors := make([]models.AuthorActivity, 0, len(authorCounts))
	for key, count := range authorCounts {
		authors = append(authors, models.AuthorActivity{
			Name:        key.name,
			Email:       key.email,
			CommitCount: count,
		})
	}
	sort.Slice(authors, func(i, j int) bool {
		if authors[i].CommitCount != authors[j].CommitCount {
			return authors[i].CommitCount > authors[j].CommitCount
		}
		if authors[i].Name != authors[j].Name {
			return authors[i].Name < authors[j].Name
		}
		return authors[i].Email < authors[j].Email
	})
	if len(authors) > top {
		authors = authors[:top]
	}
	summary.Authors = authors

	files := make([]models.FileChangeFrequency, 0, len(fileCounts))
	for path, count := range fileCounts {
		files = append(files, models.FileChangeFrequency{
			Path:        path,
			ChangeCount: count,
		})
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].ChangeCount != files[j].ChangeCount {
			return files[i].ChangeCount > files[j].ChangeCount
		}
		return files[i].Path < files[j].Path
	})
	if len(files) > top {
		files = files[:top]
	}
	summary.TopFiles = files

	extensions := make([]models.ExtensionStat, 0, len(extCommitCounts))
	for ext, commitCount := range extCommitCounts {
		extensions = append(extensions, models.ExtensionStat{
			Extension:   ext,
			FileCount:   len(extFiles[ext]),
			CommitCount: commitCount,
		})
	}
	sort.Slice(extensions, func(i, j int) bool {
		if extensions[i].CommitCount != extensions[j].CommitCount {
			return extensions[i].CommitCount > extensions[j].CommitCount
		}
		if extensions[i].FileCount != extensions[j].FileCount {
			return extensions[i].FileCount > extensions[j].FileCount
		}
		return extensions[i].Extension < extensions[j].Extension
	})
	summary.ExtensionDistribution = extensions

	sort.Slice(recent, func(i, j int) bool {
		if !recent[i].Date.Equal(recent[j].Date) {
			return recent[i].Date.After(recent[j].Date)
		}
		return recent[i].Hash < recent[j].Hash
	})
	if len(recent) > maxRecentCommits {
		recent = recent[:maxRecentCommits]
	}
	summary.RecentCommits = recent

	summary.Timeline = buildTimeline(granularity, bucketCounts, hourCounts, dayCounts, summary.TotalCommits)

	return summary, nil
}

// ValidateFilter memvalidasi format serta urutan --since/--until tanpa
// membutuhkan data repository. Error yang dikembalikan memenuhi
// errors.Is(err, ErrInvalidOptions).
func ValidateFilter(since, until string, loc *time.Location, last ...string) error {
	lastInput := ""
	if len(last) > 0 {
		lastInput = last[0]
	}
	_, _, _, _, err := resolveFilterWithLast(since, until, lastInput, loc, time.Time{})
	return err
}

// ValidateFilterWithLast memvalidasi --since/--until/--last termasuk aturan
// saling eksklusif --last dengan --since/--until, tanpa membutuhkan data
// repository. Error yang dikembalikan memenuhi errors.Is(err, ErrInvalidOptions).
func ValidateFilterWithLast(since, until, last string, loc *time.Location) error {
	_, _, _, _, err := resolveFilterWithLast(since, until, last, loc, time.Time{})
	return err
}

func resolveFilter(sinceInput, untilInput string, loc *time.Location) (time.Time, bool, time.Time, bool, error) {
	return resolveFilterWithLast(sinceInput, untilInput, "", loc, time.Time{})
}

func resolveFilterWithLast(sinceInput, untilInput, lastInput string, loc *time.Location, now time.Time) (time.Time, bool, time.Time, bool, error) {
	if loc == nil {
		loc = time.Local
	}
	if lastInput != "" {
		if sinceInput != "" || untilInput != "" {
			return time.Time{}, false, time.Time{}, false, &ValidationError{
				Field:   "last",
				Message: "--last tidak dapat digabung dengan --since atau --until",
			}
		}
		days, err := parseLast(lastInput)
		if err != nil {
			return time.Time{}, false, time.Time{}, false, err
		}
		if now.IsZero() {
			now = time.Now()
		}
		return now.Add(-time.Duration(days) * 24 * time.Hour), true, now, true, nil
	}

	since, sinceSet, err := parseSince(sinceInput, loc)
	if err != nil {
		return time.Time{}, false, time.Time{}, false, err
	}
	until, untilSet, err := parseUntil(untilInput, loc)
	if err != nil {
		return time.Time{}, false, time.Time{}, false, err
	}
	if sinceSet && untilSet && !since.Before(until) {
		return time.Time{}, false, time.Time{}, false, &ValidationError{
			Field:   "since/until",
			Message: "since harus lebih awal daripada until",
		}
	}
	return since, sinceSet, until, untilSet, nil
}

// parseLast menerima format <N>d dengan N bilangan bulat positif.
func parseLast(input string) (int, error) {
	if !lastPattern.MatchString(input) {
		return 0, &ValidationError{
			Field:   "last",
			Message: fmt.Sprintf("format %q tidak valid; gunakan <N>d dengan N bilangan bulat positif, misalnya 7d", input),
		}
	}
	days, err := strconv.Atoi(strings.TrimSuffix(input, "d"))
	if err != nil || days <= 0 || days > maxLastDays {
		return 0, &ValidationError{
			Field:   "last",
			Message: fmt.Sprintf("nilai %q di luar rentang; N harus bilangan bulat positif, misalnya 7d", input),
		}
	}
	return days, nil
}

func validateTop(top int) (int, error) {
	if top == 0 {
		return defaultTop, nil
	}
	if top < minTop || top > maxTop {
		return 0, &ValidationError{
			Field:   "top",
			Message: fmt.Sprintf("nilai %d di luar rentang %d..%d", top, minTop, maxTop),
		}
	}
	return top, nil
}

func parseSince(input string, loc *time.Location) (time.Time, bool, error) {
	if input == "" {
		return time.Time{}, false, nil
	}
	t, _, err := parseDateInput("since", input, loc)
	if err != nil {
		return time.Time{}, false, err
	}
	return t, true, nil
}

func parseUntil(input string, loc *time.Location) (time.Time, bool, error) {
	if input == "" {
		return time.Time{}, false, nil
	}
	t, dateOnly, err := parseDateInput("until", input, loc)
	if err != nil {
		return time.Time{}, false, err
	}
	if dateOnly {
		t = t.AddDate(0, 0, 1)
	}
	return t, true, nil
}

func parseDateInput(field, input string, loc *time.Location) (time.Time, bool, error) {
	if isDateOnly(input) {
		t, err := time.ParseInLocation("2006-01-02", input, loc)
		if err == nil {
			return t, true, nil
		}
		return time.Time{}, false, invalidDateError(field, input)
	}

	t, err := time.Parse(time.RFC3339, input)
	if err != nil {
		return time.Time{}, false, invalidDateError(field, input)
	}
	return t, false, nil
}

func invalidDateError(field, input string) error {
	return &ValidationError{
		Field:   field,
		Message: fmt.Sprintf("format tanggal %q tidak valid; gunakan YYYY-MM-DD atau RFC3339 dengan offset eksplisit", input),
	}
}

func isDateOnly(input string) bool {
	if len(input) != len("2006-01-02") || input[4] != '-' || input[7] != '-' {
		return false
	}
	for i := 0; i < len(input); i++ {
		if i == 4 || i == 7 {
			continue
		}
		if input[i] < '0' || input[i] > '9' {
			return false
		}
	}
	return true
}

func shortHash(hash string) string {
	if len(hash) > 7 {
		return hash[:7]
	}
	return hash
}

// extensionFor menentukan ekstensi deterministik dari path:
//   - path.Ext dipakai apa adanya (mis. ".go", ".md");
//   - dotfile tanpa ekstensi lain (mis. ".gitignore", "dir/.env") memakai nama
//     dotfile itu sendiri;
//   - file tanpa ekstensi memakai "(no ext)".
func extensionFor(p string) string {
	base := pathpkg.Base(p)
	ext := pathpkg.Ext(base)
	if ext == "" {
		if strings.HasPrefix(base, ".") && base != "." && base != ".." {
			return base
		}
		return "(no ext)"
	}
	if strings.HasPrefix(base, ".") && ext == base {
		return base
	}
	return ext
}

func timelineGranularity(since time.Time, sinceSet bool, until time.Time, untilSet bool, minDate, maxDate time.Time, minMaxSet bool) models.TimelineGranularity {
	start, end := time.Time{}, time.Time{}
	if sinceSet {
		start = since
	} else if minMaxSet {
		start = minDate
	}
	if untilSet {
		end = until
	} else if minMaxSet {
		end = maxDate
	}
	if start.IsZero() || end.IsZero() || !end.After(start) {
		return models.GranularityDaily
	}
	days := end.Sub(start).Hours() / 24
	switch {
	case days <= dailyMaxDays:
		return models.GranularityDaily
	case days <= weeklyMaxDays:
		return models.GranularityWeekly
	default:
		return models.GranularityMonthly
	}
}

func timelinePeriod(granularity models.TimelineGranularity, t time.Time) string {
	switch granularity {
	case models.GranularityWeekly:
		year, week := t.ISOWeek()
		return fmt.Sprintf("%04d-W%02d", year, week)
	case models.GranularityMonthly:
		return t.Format("2006-01")
	default:
		return t.Format("2006-01-02")
	}
}

func isoWeekdayIndex(w time.Weekday) int {
	if w == time.Sunday {
		return 6
	}
	return int(w) - 1
}

var dayNames = []string{"Senin", "Selasa", "Rabu", "Kamis", "Jumat", "Sabtu", "Minggu"}

func buildTimeline(granularity models.TimelineGranularity, buckets map[string]int, hourCounts, dayCounts []int, total int) models.ActivityTimeline {
	periods := make([]string, 0, len(buckets))
	for period := range buckets {
		periods = append(periods, period)
	}
	sort.Strings(periods)

	bucketList := make([]models.TimeBucket, 0, len(periods))
	for _, period := range periods {
		bucketList = append(bucketList, models.TimeBucket{
			Period:      period,
			CommitCount: buckets[period],
		})
	}

	byHour := make([]models.HourDist, 0, hoursPerDay)
	for hour := 0; hour < hoursPerDay; hour++ {
		count := hourCounts[hour]
		byHour = append(byHour, models.HourDist{
			Hour:        hour,
			CommitCount: count,
			Percent:     percentOf(count, total),
		})
	}

	byDay := make([]models.DayOfWeekDist, 0, daysPerWeek)
	for i, name := range dayNames {
		count := dayCounts[i]
		byDay = append(byDay, models.DayOfWeekDist{
			Day:         name,
			CommitCount: count,
			Percent:     percentOf(count, total),
		})
	}

	return models.ActivityTimeline{
		Granularity: granularity,
		Buckets:     bucketList,
		ByHour:      byHour,
		ByDayOfWeek: byDay,
	}
}

func percentOf(count, total int) float64 {
	if total == 0 {
		return 0
	}
	return float64(count) * 100 / float64(total)
}
