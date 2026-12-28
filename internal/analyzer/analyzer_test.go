package analyzer_test

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/mdeaupu/gitveyra/internal/analyzer"
	"github.com/mdeaupu/gitveyra/internal/models"
)

func mustRFC3339(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		t.Fatalf("time.Parse(RFC3339, %q) error = %v", value, err)
	}
	return parsed
}

func fileCommit(t *testing.T, hash, date string) models.CommitRecord {
	t.Helper()
	return models.CommitRecord{
		Hash:    hash,
		Author:  "Author " + hash,
		Email:   hash + "@example.com",
		Date:    mustRFC3339(t, date),
		Subject: "subject " + hash,
		Files:   []string{hash + ".txt"},
	}
}

func filePaths(files []models.FileChangeFrequency) []string {
	paths := make([]string, len(files))
	for i, file := range files {
		paths[i] = file.Path
	}
	return paths
}

func cloneCommits(commits []models.CommitRecord) []models.CommitRecord {
	cloned := make([]models.CommitRecord, len(commits))
	for i, commit := range commits {
		cloned[i] = commit
		if commit.Files != nil {
			cloned[i].Files = make([]string, len(commit.Files))
			copy(cloned[i].Files, commit.Files)
		}
	}
	return cloned
}

func TestAnalyzeDateRangeFilter(t *testing.T) {
	locWIB := time.FixedZone("WIB", 7*60*60)
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

	tests := []struct {
		name      string
		location  *time.Location
		since     string
		until     string
		commits   []models.CommitRecord
		wantTotal int
		wantPaths []string
		wantSince string
		wantUntil string
	}{
		{
			name:     "YYYY-MM-DD [since, until)",
			location: locWIB,
			since:    "2026-12-01",
			until:    "2026-12-31",
			commits: []models.CommitRecord{
				fileCommit(t, "a-before", "2026-11-30T23:59:59+07:00"),
				fileCommit(t, "b-since", "2026-12-01T00:00:00+07:00"),
				fileCommit(t, "c-inside", "2026-12-15T12:00:00+07:00"),
				fileCommit(t, "d-last", "2026-12-31T23:59:59+07:00"),
				fileCommit(t, "e-until", "2027-01-01T00:00:00+07:00"),
			},
			wantTotal: 3,
			wantPaths: []string{"b-since.txt", "c-inside.txt", "d-last.txt"},
			wantSince: "2026-12-01T00:00:00+07:00",
			wantUntil: "2027-01-01T00:00:00+07:00",
		},
		{
			name:     "RFC3339 different offsets",
			location: time.UTC,
			since:    "2026-12-01T08:00:00+07:00",
			until:    "2026-12-01T03:00:00Z",
			commits: []models.CommitRecord{
				fileCommit(t, "a-before", "2026-12-01T07:59:59+07:00"),
				fileCommit(t, "b-since-exact", "2026-12-01T08:00:00+07:00"),
				fileCommit(t, "c-other-offset", "2026-12-01T10:00:00+08:00"),
				fileCommit(t, "d-just-before", "2026-12-01T09:59:59+07:00"),
				fileCommit(t, "e-until-exact", "2026-12-01T10:00:00+07:00"),
			},
			wantTotal: 3,
			wantPaths: []string{"b-since-exact.txt", "c-other-offset.txt", "d-just-before.txt"},
			wantSince: "2026-12-01T08:00:00+07:00",
			wantUntil: "2026-12-01T03:00:00Z",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			summary, err := analyzer.Analyze(
				models.RepoInfo{Path: "/repo", Branch: "main"},
				tt.commits,
				analyzer.Options{
					Since:    tt.since,
					Until:    tt.until,
					Top:      100,
					Location: tt.location,
					Now:      now,
				},
			)
			if err != nil {
				t.Fatalf("Analyze() error = %v", err)
			}
			if summary.TotalCommits != tt.wantTotal {
				t.Errorf("TotalCommits = %d, want %d", summary.TotalCommits, tt.wantTotal)
			}
			if got := filePaths(summary.TopFiles); !reflect.DeepEqual(got, tt.wantPaths) {
				t.Errorf("TopFiles paths = %v, want %v", got, tt.wantPaths)
			}
			if summary.Since == nil {
				t.Fatal("Since = nil, want non-nil")
			}
			if got := summary.Since.Format(time.RFC3339); got != tt.wantSince {
				t.Errorf("Since = %q, want %q", got, tt.wantSince)
			}
			if summary.Until == nil {
				t.Fatal("Until = nil, want non-nil")
			}
			if got := summary.Until.Format(time.RFC3339); got != tt.wantUntil {
				t.Errorf("Until = %q, want %q", got, tt.wantUntil)
			}
			if summary.SinceInput != tt.since {
				t.Errorf("SinceInput = %q, want %q", summary.SinceInput, tt.since)
			}
			if summary.UntilInput != tt.until {
				t.Errorf("UntilInput = %q, want %q", summary.UntilInput, tt.until)
			}
			if !summary.GeneratedAt.Equal(now) {
				t.Errorf("GeneratedAt = %v, want %v", summary.GeneratedAt, now)
			}
		})
	}
}

func TestAnalyzeValidationErrors(t *testing.T) {
	tests := []struct {
		name      string
		opts      analyzer.Options
		wantField string
	}{
		{
			name:      "since equal until RFC3339",
			opts:      analyzer.Options{Since: "2026-12-01T00:00:00Z", Until: "2026-12-01T00:00:00Z"},
			wantField: "since/until",
		},
		{
			name:      "since after until different offsets",
			opts:      analyzer.Options{Since: "2026-12-01T08:00:00+07:00", Until: "2026-12-01T00:00:00Z"},
			wantField: "since/until",
		},
		{
			name:      "since after until date only",
			opts:      analyzer.Options{Since: "2026-12-02", Until: "2026-12-01"},
			wantField: "since/until",
		},
		{
			name:      "since invalid short date",
			opts:      analyzer.Options{Since: "2026-1-1"},
			wantField: "since",
		},
		{
			name:      "since timestamp without offset",
			opts:      analyzer.Options{Since: "2026-12-01T08:00:00"},
			wantField: "since",
		},
		{
			name:      "since space separator",
			opts:      analyzer.Options{Since: "2026-12-01 08:00:00Z"},
			wantField: "since",
		},
		{
			name:      "since invalid month",
			opts:      analyzer.Options{Since: "2026-13-01"},
			wantField: "since",
		},
		{
			name:      "since invalid day",
			opts:      analyzer.Options{Since: "2026-02-30"},
			wantField: "since",
		},
		{
			name:      "since leading whitespace",
			opts:      analyzer.Options{Since: " 2026-12-01"},
			wantField: "since",
		},
		{
			name:      "until invalid date format",
			opts:      analyzer.Options{Until: "2026/12/01"},
			wantField: "until",
		},
		{
			name:      "until timestamp without offset",
			opts:      analyzer.Options{Until: "2026-12-01T08:00:00"},
			wantField: "until",
		},
		{
			name:      "until garbage",
			opts:      analyzer.Options{Until: "not-a-date"},
			wantField: "until",
		},
		{
			name:      "top negative",
			opts:      analyzer.Options{Top: -1},
			wantField: "top",
		},
		{
			name:      "top above maximum",
			opts:      analyzer.Options{Top: 101},
			wantField: "top",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			summary, err := analyzer.Analyze(models.RepoInfo{Path: "/repo"}, nil, tt.opts)
			if err == nil {
				t.Fatal("Analyze() error = nil, want validation error")
			}
			if !reflect.DeepEqual(summary, models.ActivitySummary{}) {
				t.Errorf("summary = %+v, want zero ActivitySummary", summary)
			}
			if !errors.Is(err, analyzer.ErrInvalidOptions) {
				t.Errorf("errors.Is(err, ErrInvalidOptions) = false, err = %v", err)
			}
			var validationErr *analyzer.ValidationError
			if !errors.As(err, &validationErr) {
				t.Fatalf("errors.As(err, *ValidationError) = false, err = %v", err)
			}
			if validationErr.Field != tt.wantField {
				t.Errorf("ValidationError.Field = %q, want %q", validationErr.Field, tt.wantField)
			}
		})
	}
}

func TestAnalyzeTopValuesAndTruncation(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	var commits []models.CommitRecord
	for authorIdx := 0; authorIdx < 7; authorIdx++ {
		count := 7 - authorIdx
		for commitIdx := 0; commitIdx < count; commitIdx++ {
			commits = append(commits, models.CommitRecord{
				Hash:    fmt.Sprintf("h-%02d-%02d", authorIdx, commitIdx),
				Author:  fmt.Sprintf("author-%d", authorIdx+1),
				Email:   fmt.Sprintf("author-%d@example.com", authorIdx+1),
				Date:    base.Add(time.Duration(len(commits)) * time.Minute),
				Subject: "commit",
				Files:   []string{fmt.Sprintf("file-%d.txt", authorIdx+1)},
			})
		}
	}

	tests := []struct {
		name    string
		top     int
		wantLen int
	}{
		{name: "default top 5 when zero", top: 0, wantLen: 5},
		{name: "minimum top 1", top: 1, wantLen: 1},
		{name: "top 2", top: 2, wantLen: 2},
		{name: "maximum top 100 keeps all", top: 100, wantLen: 7},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			summary, err := analyzer.Analyze(
				models.RepoInfo{Path: "/repo"},
				commits,
				analyzer.Options{Top: tt.top, Location: time.UTC, Now: now},
			)
			if err != nil {
				t.Fatalf("Analyze() error = %v", err)
			}

			wantAuthors := make([]models.AuthorActivity, tt.wantLen)
			wantFiles := make([]models.FileChangeFrequency, tt.wantLen)
			for i := 0; i < tt.wantLen; i++ {
				wantAuthors[i] = models.AuthorActivity{
					Name:        fmt.Sprintf("author-%d", i+1),
					Email:       fmt.Sprintf("author-%d@example.com", i+1),
					CommitCount: 7 - i,
				}
				wantFiles[i] = models.FileChangeFrequency{
					Path:        fmt.Sprintf("file-%d.txt", i+1),
					ChangeCount: 7 - i,
				}
			}

			if !reflect.DeepEqual(summary.Authors, wantAuthors) {
				t.Errorf("Authors = %+v, want %+v", summary.Authors, wantAuthors)
			}
			if !reflect.DeepEqual(summary.TopFiles, wantFiles) {
				t.Errorf("TopFiles = %+v, want %+v", summary.TopFiles, wantFiles)
			}
		})
	}
}

func TestAnalyzeEmptyAndNoMatch(t *testing.T) {
	loc := time.FixedZone("WIB", 7*60*60)
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	repo := models.RepoInfo{
		Path:      "D:/repo",
		Branch:    "main",
		HeadOID:   "0123456789abcdef0123456789abcdef01234567",
		IsDirty:   true,
		Changes:   []string{"?? file.txt"},
		CheckedAt: now,
	}
	commits := []models.CommitRecord{
		fileCommit(t, "nov", "2026-11-30T23:59:59+07:00"),
		fileCommit(t, "jan", "2027-01-01T00:00:00+07:00"),
	}

	tests := []struct {
		name     string
		commits  []models.CommitRecord
		opts     analyzer.Options
		filtered bool
	}{
		{
			name:    "empty repository without filter",
			commits: nil,
			opts:    analyzer.Options{Location: loc, Now: now},
		},
		{
			name:     "empty repository with filter",
			commits:  nil,
			opts:     analyzer.Options{Since: "2026-12-01", Until: "2026-12-02", Location: loc, Now: now},
			filtered: true,
		},
		{
			name:     "filter matches nothing",
			commits:  commits,
			opts:     analyzer.Options{Since: "2026-12-01", Until: "2026-12-02", Location: loc, Now: now},
			filtered: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			summary, err := analyzer.Analyze(repo, tt.commits, tt.opts)
			if err != nil {
				t.Fatalf("Analyze() error = %v", err)
			}
			if summary.TotalCommits != 0 {
				t.Errorf("TotalCommits = %d, want 0", summary.TotalCommits)
			}
			if summary.LatestCommit != nil {
				t.Errorf("LatestCommit = %+v, want nil", summary.LatestCommit)
			}
			if len(summary.Authors) != 0 {
				t.Errorf("len(Authors) = %d, want 0", len(summary.Authors))
			}
			if len(summary.TopFiles) != 0 {
				t.Errorf("len(TopFiles) = %d, want 0", len(summary.TopFiles))
			}
			if !reflect.DeepEqual(summary.Repo, repo) {
				t.Errorf("Repo = %+v, want %+v", summary.Repo, repo)
			}
			if !summary.GeneratedAt.Equal(now) {
				t.Errorf("GeneratedAt = %v, want %v", summary.GeneratedAt, now)
			}
			if summary.SinceInput != tt.opts.Since {
				t.Errorf("SinceInput = %q, want %q", summary.SinceInput, tt.opts.Since)
			}
			if summary.UntilInput != tt.opts.Until {
				t.Errorf("UntilInput = %q, want %q", summary.UntilInput, tt.opts.Until)
			}
			if !tt.filtered {
				if summary.Since != nil || summary.Until != nil {
					t.Errorf("Since/Until = %v/%v, want nil/nil", summary.Since, summary.Until)
				}
				return
			}
			wantSince := time.Date(2026, 12, 1, 0, 0, 0, 0, loc)
			wantUntil := time.Date(2026, 12, 3, 0, 0, 0, 0, loc)
			if summary.Since == nil || !summary.Since.Equal(wantSince) {
				t.Errorf("Since = %v, want %v", summary.Since, wantSince)
			}
			if summary.Until == nil || !summary.Until.Equal(wantUntil) {
				t.Errorf("Until = %v, want %v", summary.Until, wantUntil)
			}
		})
	}
}

func TestAnalyzeAuthorIdentityExact(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	commits := []models.CommitRecord{
		{
			Hash:   "h1",
			Author: "Alice",
			Email:  "one@example.com",
			Date:   mustRFC3339(t, "2026-01-01T00:00:00Z"),
			Files:  []string{"a.txt"},
		},
		{
			Hash:   "h2",
			Author: "Alice",
			Email:  "two@example.com",
			Date:   mustRFC3339(t, "2026-01-02T00:00:00Z"),
			Files:  []string{"a.txt"},
		},
		{
			Hash:   "h3",
			Author: "Alice",
			Email:  "one@example.com",
			Date:   mustRFC3339(t, "2026-01-03T00:00:00Z"),
			Files:  []string{"b.txt"},
		},
		{
			Hash:   "h4",
			Author: "Alice ",
			Email:  "one@example.com",
			Date:   mustRFC3339(t, "2026-01-04T00:00:00Z"),
			Files:  []string{"c.txt"},
		},
	}

	summary, err := analyzer.Analyze(
		models.RepoInfo{Path: "/repo"},
		commits,
		analyzer.Options{Top: 100, Location: time.UTC, Now: now},
	)
	if err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}

	want := []models.AuthorActivity{
		{Name: "Alice", Email: "one@example.com", CommitCount: 2},
		{Name: "Alice", Email: "two@example.com", CommitCount: 1},
		{Name: "Alice ", Email: "one@example.com", CommitCount: 1},
	}
	if !reflect.DeepEqual(summary.Authors, want) {
		t.Errorf("Authors = %+v, want %+v", summary.Authors, want)
	}
}

func TestAnalyzeMergeAndFileDeduplication(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	commits := []models.CommitRecord{
		{
			Hash:    "merge-old",
			Author:  "Alice",
			Email:   "alice@example.com",
			Date:    mustRFC3339(t, "2026-01-01T00:00:00Z"),
			IsMerge: true,
			Files:   []string{"merge.x", "merge.x"},
		},
		{
			Hash:    "normal-1",
			Author:  "Alice",
			Email:   "alice@example.com",
			Date:    mustRFC3339(t, "2026-01-02T00:00:00Z"),
			IsMerge: false,
			Files:   []string{"dup.go", "dup.go", "readme.md"},
		},
		{
			Hash:    "normal-2",
			Author:  "Bob",
			Email:   "bob@example.com",
			Date:    mustRFC3339(t, "2026-01-03T00:00:00Z"),
			IsMerge: false,
			Files:   []string{"dup.go"},
		},
		{
			Hash:    "empty-normal",
			Author:  "Alice",
			Email:   "alice@example.com",
			Date:    mustRFC3339(t, "2026-01-04T00:00:00Z"),
			IsMerge: false,
			Files:   nil,
		},
		{
			Hash:    "merge-latest",
			Author:  "Bob",
			Email:   "bob@example.com",
			Date:    mustRFC3339(t, "2026-01-05T00:00:00Z"),
			IsMerge: true,
			Files:   []string{"dup.go", "merge.x"},
		},
	}

	summary, err := analyzer.Analyze(
		models.RepoInfo{Path: "/repo"},
		commits,
		analyzer.Options{Top: 100, Location: time.UTC, Now: now},
	)
	if err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}

	if summary.TotalCommits != 5 {
		t.Errorf("TotalCommits = %d, want 5", summary.TotalCommits)
	}
	wantAuthors := []models.AuthorActivity{
		{Name: "Alice", Email: "alice@example.com", CommitCount: 3},
		{Name: "Bob", Email: "bob@example.com", CommitCount: 2},
	}
	if !reflect.DeepEqual(summary.Authors, wantAuthors) {
		t.Errorf("Authors = %+v, want %+v", summary.Authors, wantAuthors)
	}
	wantFiles := []models.FileChangeFrequency{
		{Path: "dup.go", ChangeCount: 2},
		{Path: "readme.md", ChangeCount: 1},
	}
	if !reflect.DeepEqual(summary.TopFiles, wantFiles) {
		t.Errorf("TopFiles = %+v, want %+v", summary.TopFiles, wantFiles)
	}
	if summary.LatestCommit == nil || summary.LatestCommit.Hash != "merge-latest" {
		t.Errorf("LatestCommit = %+v, want merge-latest", summary.LatestCommit)
	}
}

func TestAnalyzeTieBreakers(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

	t.Run("authors by name then email bytewise", func(t *testing.T) {
		commits := []models.CommitRecord{
			{Hash: "h1", Author: "Bob", Email: "a@example.com", Date: mustRFC3339(t, "2026-01-01T00:00:00Z")},
			{Hash: "h2", Author: "Alice", Email: "z@example.com", Date: mustRFC3339(t, "2026-01-02T00:00:00Z")},
			{Hash: "h3", Author: "Alice", Email: "a@example.com", Date: mustRFC3339(t, "2026-01-03T00:00:00Z")},
		}
		summary, err := analyzer.Analyze(
			models.RepoInfo{Path: "/repo"},
			commits,
			analyzer.Options{Top: 100, Location: time.UTC, Now: now},
		)
		if err != nil {
			t.Fatalf("Analyze() error = %v", err)
		}
		want := []models.AuthorActivity{
			{Name: "Alice", Email: "a@example.com", CommitCount: 1},
			{Name: "Alice", Email: "z@example.com", CommitCount: 1},
			{Name: "Bob", Email: "a@example.com", CommitCount: 1},
		}
		if !reflect.DeepEqual(summary.Authors, want) {
			t.Errorf("Authors = %+v, want %+v", summary.Authors, want)
		}
	})

	t.Run("files by path bytewise", func(t *testing.T) {
		commits := []models.CommitRecord{
			{
				Hash:   "f1",
				Author: "Author",
				Email:  "author@example.com",
				Date:   mustRFC3339(t, "2026-01-01T00:00:00Z"),
				Files:  []string{"b.txt", "a.txt"},
			},
			{
				Hash:   "f2",
				Author: "Author",
				Email:  "author@example.com",
				Date:   mustRFC3339(t, "2026-01-02T00:00:00Z"),
				Files:  []string{"A.txt", "b.txt"},
			},
			{
				Hash:   "f3",
				Author: "Author",
				Email:  "author@example.com",
				Date:   mustRFC3339(t, "2026-01-03T00:00:00Z"),
				Files:  []string{"a.txt", "A.txt"},
			},
		}
		summary, err := analyzer.Analyze(
			models.RepoInfo{Path: "/repo"},
			commits,
			analyzer.Options{Top: 100, Location: time.UTC, Now: now},
		)
		if err != nil {
			t.Fatalf("Analyze() error = %v", err)
		}
		want := []models.FileChangeFrequency{
			{Path: "A.txt", ChangeCount: 2},
			{Path: "a.txt", ChangeCount: 2},
			{Path: "b.txt", ChangeCount: 2},
		}
		if !reflect.DeepEqual(summary.TopFiles, want) {
			t.Errorf("TopFiles = %+v, want %+v", summary.TopFiles, want)
		}
	})

	t.Run("latest commit by hash bytewise on equal instant", func(t *testing.T) {
		commits := []models.CommitRecord{
			{
				Hash:   "ffff",
				Author: "Author",
				Email:  "author@example.com",
				Date:   mustRFC3339(t, "2026-01-02T00:00:00Z"),
				Files:  []string{"f1.txt"},
			},
			{
				Hash:   "0000",
				Author: "Author",
				Email:  "author@example.com",
				Date:   mustRFC3339(t, "2026-01-01T00:00:00Z"),
				Files:  []string{"f2.txt"},
			},
			{
				Hash:   "aaaa",
				Author: "Author",
				Email:  "author@example.com",
				Date:   mustRFC3339(t, "2026-01-02T07:00:00+07:00"),
				Files:  []string{"f3.txt"},
			},
			{
				Hash:   "cccc",
				Author: "Author",
				Email:  "author@example.com",
				Date:   mustRFC3339(t, "2026-01-02T00:00:00Z"),
				Files:  []string{"f4.txt"},
			},
		}
		original := cloneCommits(commits)

		summary, err := analyzer.Analyze(
			models.RepoInfo{Path: "/repo"},
			commits,
			analyzer.Options{Top: 100, Location: time.UTC, Now: now},
		)
		if err != nil {
			t.Fatalf("Analyze() error = %v", err)
		}
		if summary.LatestCommit == nil {
			t.Fatal("LatestCommit = nil, want non-nil")
		}
		if summary.LatestCommit.Hash != "aaaa" {
			t.Errorf("LatestCommit.Hash = %q, want %q", summary.LatestCommit.Hash, "aaaa")
		}
		wantDate := mustRFC3339(t, "2026-01-02T00:00:00Z")
		if !summary.LatestCommit.Date.Equal(wantDate) {
			t.Errorf("LatestCommit.Date = %v, want instant %v", summary.LatestCommit.Date, wantDate)
		}

		summary.LatestCommit.Subject = "changed"
		summary.LatestCommit.Files[0] = "changed.txt"
		if !reflect.DeepEqual(commits, original) {
			t.Errorf("input commits mutated: got %+v, want %+v", commits, original)
		}
	})
}

func TestAnalyzeDefaultLocationAndNow(t *testing.T) {
	before := time.Now()
	summary, err := analyzer.Analyze(
		models.RepoInfo{Path: "/repo"},
		nil,
		analyzer.Options{Since: "2026-01-15"},
	)
	after := time.Now()
	if err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}
	if summary.GeneratedAt.Before(before) || summary.GeneratedAt.After(after) {
		t.Errorf("GeneratedAt = %v, want between %v and %v", summary.GeneratedAt, before, after)
	}
	if summary.GeneratedAt.Location() != time.Local {
		t.Errorf("GeneratedAt.Location() = %v, want time.Local", summary.GeneratedAt.Location())
	}
	if summary.Since == nil {
		t.Fatal("Since = nil, want non-nil")
	}
	wantSince := time.Date(2026, 1, 15, 0, 0, 0, 0, time.Local)
	if !summary.Since.Equal(wantSince) || summary.Since.Location() != time.Local {
		t.Errorf("Since = %v, want %v in time.Local", summary.Since, wantSince)
	}
	if summary.Until != nil {
		t.Errorf("Until = %v, want nil", summary.Until)
	}
}

func TestAnalyzeDeterministicRepeatedRuns(t *testing.T) {
	loc := time.FixedZone("WIB", 7*60*60)
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	commits := []models.CommitRecord{
		{
			Hash:   "h01",
			Author: "Zed",
			Email:  "z@example.com",
			Date:   mustRFC3339(t, "2026-11-30T23:59:59+07:00"),
			Files:  []string{"skip.txt"},
		},
		{
			Hash:   "h02",
			Author: "Alice",
			Email:  "a@example.com",
			Date:   mustRFC3339(t, "2026-12-01T00:00:00+07:00"),
			Files:  []string{"a.go", "b.go", "a.go"},
		},
		{
			Hash:   "h03",
			Author: "Bob",
			Email:  "b@example.com",
			Date:   mustRFC3339(t, "2026-12-05T10:00:00+07:00"),
			Files:  []string{"b.go"},
		},
		{
			Hash:    "h04",
			Author:  "Alice",
			Email:   "a@example.com",
			Date:    mustRFC3339(t, "2026-12-10T10:00:00+07:00"),
			IsMerge: true,
			Files:   []string{"merge.go"},
		},
		{
			Hash:   "h05",
			Author: "Bob",
			Email:  "b@example.com",
			Date:   mustRFC3339(t, "2026-12-10T03:00:00Z"),
			Files:  []string{"a.go", "c.go"},
		},
		{
			Hash:   "h06",
			Author: "Carol",
			Email:  "c@example.com",
			Date:   mustRFC3339(t, "2026-12-20T00:00:00+07:00"),
			Files:  []string{"c.go"},
		},
		{
			Hash:   "h07",
			Author: "Alice ",
			Email:  "a@example.com",
			Date:   mustRFC3339(t, "2026-12-25T00:00:00+07:00"),
			Files:  []string{"d.go"},
		},
		{
			Hash:   "h08",
			Author: "Zed",
			Email:  "z@example.com",
			Date:   mustRFC3339(t, "2026-12-31T23:59:59+07:00"),
			Files:  []string{"z.go"},
		},
		{
			Hash:   "h09",
			Author: "Zed",
			Email:  "z@example.com",
			Date:   mustRFC3339(t, "2027-01-01T00:00:00+07:00"),
			Files:  []string{"after.txt"},
		},
	}
	original := cloneCommits(commits)
	opts := analyzer.Options{
		Since:    "2026-12-01",
		Until:    "2026-12-31",
		Top:      3,
		Location: loc,
		Now:      now,
	}

	first, err := analyzer.Analyze(models.RepoInfo{Path: "/repo"}, commits, opts)
	if err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}
	for i := 0; i < 25; i++ {
		got, err := analyzer.Analyze(models.RepoInfo{Path: "/repo"}, commits, opts)
		if err != nil {
			t.Fatalf("Analyze() run %d error = %v", i, err)
		}
		if !reflect.DeepEqual(got, first) {
			t.Fatalf("Analyze() run %d = %+v, want %+v", i, got, first)
		}
	}

	reversed := make([]models.CommitRecord, len(commits))
	for i := range commits {
		reversed[i] = commits[len(commits)-1-i]
	}
	reversed = cloneCommits(reversed)
	fromReversed, err := analyzer.Analyze(models.RepoInfo{Path: "/repo"}, reversed, opts)
	if err != nil {
		t.Fatalf("Analyze() reversed error = %v", err)
	}
	if !reflect.DeepEqual(fromReversed, first) {
		t.Errorf("Analyze() with reversed input = %+v, want %+v", fromReversed, first)
	}
	if !reflect.DeepEqual(commits, original) {
		t.Errorf("input commits mutated: got %+v, want %+v", commits, original)
	}
}
