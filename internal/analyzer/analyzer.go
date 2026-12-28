package analyzer

import (
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/mdeaupu/gitveyra/internal/models"
)

const (
	defaultTop = 5
	minTop     = 1
	maxTop     = 100
)

var ErrInvalidOptions = errors.New("opsi analisis tidak valid")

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

	since, sinceSet, until, untilSet, err := resolveFilter(opts.Since, opts.Until, loc)
	if err != nil {
		return models.ActivitySummary{}, err
	}

	summary := models.ActivitySummary{
		Repo:        repo,
		SinceInput:  opts.Since,
		UntilInput:  opts.Until,
		Authors:     make([]models.AuthorActivity, 0),
		TopFiles:    make([]models.FileChangeFrequency, 0),
		GeneratedAt: generatedAt,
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

	for _, commit := range commits {
		if sinceSet && commit.Date.Before(since) {
			continue
		}
		if untilSet && !commit.Date.Before(until) {
			continue
		}

		summary.TotalCommits++
		key := authorKey{name: commit.Author, email: commit.Email}
		authorCounts[key]++

		if !commit.IsMerge {
			seen := make(map[string]struct{}, len(commit.Files))
			for _, path := range commit.Files {
				if _, ok := seen[path]; ok {
					continue
				}
				seen[path] = struct{}{}
				fileCounts[path]++
			}
		}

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

	return summary, nil
}

// ValidateFilter memvalidasi format serta urutan --since/--until tanpa
// membutuhkan data repository. Error yang dikembalikan memenuhi
// errors.Is(err, ErrInvalidOptions).
func ValidateFilter(since, until string, loc *time.Location) error {
	_, _, _, _, err := resolveFilter(since, until, loc)
	return err
}

func resolveFilter(sinceInput, untilInput string, loc *time.Location) (time.Time, bool, time.Time, bool, error) {
	if loc == nil {
		loc = time.Local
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
