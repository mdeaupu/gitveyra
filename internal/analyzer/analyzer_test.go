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

func TestAnalyzeLastFilter(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name      string
		last      string
		commits   []models.CommitRecord
		wantTotal int
		wantSince string
		wantUntil string
	}{
		{
			name: "7d half-open range against opts.Now",
			last: "7d",
			commits: []models.CommitRecord{
				fileCommit(t, "before", "2026-12-21T09:59:59Z"),
				fileCommit(t, "since-exact", "2026-12-21T10:00:00Z"),
				fileCommit(t, "inside", "2026-12-25T12:00:00+07:00"),
				fileCommit(t, "until-before", "2026-12-28T09:59:59Z"),
				fileCommit(t, "until-exact", "2026-12-28T10:00:00Z"),
				fileCommit(t, "after", "2026-12-29T00:00:00Z"),
			},
			wantTotal: 3,
			wantSince: "2026-12-21T10:00:00Z",
			wantUntil: "2026-12-28T10:00:00Z",
		},
		{
			name: "30d includes boundary",
			last: "30d",
			commits: []models.CommitRecord{
				fileCommit(t, "out", "2026-11-28T09:59:59Z"),
				fileCommit(t, "in", "2026-11-28T10:00:00Z"),
			},
			wantTotal: 1,
			wantSince: "2026-11-28T10:00:00Z",
			wantUntil: "2026-12-28T10:00:00Z",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			summary, err := analyzer.Analyze(
				models.RepoInfo{Path: "/repo"},
				tt.commits,
				analyzer.Options{Last: tt.last, Location: time.UTC, Now: now},
			)
			if err != nil {
				t.Fatalf("Analyze() error = %v", err)
			}
			if summary.TotalCommits != tt.wantTotal {
				t.Errorf("TotalCommits = %d, want %d", summary.TotalCommits, tt.wantTotal)
			}
			if summary.LastInput != tt.last {
				t.Errorf("LastInput = %q, want %q", summary.LastInput, tt.last)
			}
			if summary.SinceInput != "" || summary.UntilInput != "" {
				t.Errorf("SinceInput/UntilInput = %q/%q, want empty", summary.SinceInput, summary.UntilInput)
			}
			if summary.Since == nil || summary.Since.Format(time.RFC3339) != tt.wantSince {
				t.Errorf("Since = %v, want %q", summary.Since, tt.wantSince)
			}
			if summary.Until == nil || summary.Until.Format(time.RFC3339) != tt.wantUntil {
				t.Errorf("Until = %v, want %q", summary.Until, tt.wantUntil)
			}
		})
	}
}

func TestAnalyzeLastValidationErrors(t *testing.T) {
	tests := []struct {
		name string
		opts analyzer.Options
	}{
		{name: "zero days", opts: analyzer.Options{Last: "0d"}},
		{name: "negative days", opts: analyzer.Options{Last: "-5d"}},
		{name: "hours suffix", opts: analyzer.Options{Last: "7h"}},
		{name: "garbage", opts: analyzer.Options{Last: "abc"}},
		{name: "uppercase suffix", opts: analyzer.Options{Last: "7D"}},
		{name: "plus sign", opts: analyzer.Options{Last: "+7d"}},
		{name: "leading whitespace", opts: analyzer.Options{Last: " 7d"}},
		{name: "missing digits", opts: analyzer.Options{Last: "d"}},
		{name: "last with since", opts: analyzer.Options{Last: "7d", Since: "2026-12-01"}},
		{name: "last with until", opts: analyzer.Options{Last: "7d", Until: "2026-12-31"}},
		{name: "last with since and until", opts: analyzer.Options{Last: "7d", Since: "2026-12-01", Until: "2026-12-31"}},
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
			if validationErr.Field != "last" {
				t.Errorf("ValidationError.Field = %q, want %q", validationErr.Field, "last")
			}
		})
	}
}

func TestValidateFilterWithLast(t *testing.T) {
	loc := time.UTC
	if err := analyzer.ValidateFilter("", "", loc, "7d"); err != nil {
		t.Errorf("ValidateFilter(valid last) error = %v", err)
	}
	if err := analyzer.ValidateFilter("2026-12-01", "", loc, "7d"); err == nil {
		t.Error("ValidateFilter(last with since) error = nil, want error")
	} else if !errors.Is(err, analyzer.ErrInvalidOptions) {
		t.Errorf("ValidateFilter(last with since) errors.Is ErrInvalidOptions = false, err = %v", err)
	}
	if err := analyzer.ValidateFilter("", "", loc, "0d"); err == nil {
		t.Error("ValidateFilter(0d) error = nil, want error")
	}
	if err := analyzer.ValidateFilter("2026-12-01", "2026-12-31", loc); err != nil {
		t.Errorf("ValidateFilter(since, until) error = %v", err)
	}
}

func TestAnalyzeStoresFilterMetadata(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	commits := []models.CommitRecord{
		{
			Hash:         "h1",
			Author:       "Alice",
			Email:        "alice@example.com",
			Date:         mustRFC3339(t, "2026-12-27T00:00:00Z"),
			Subject:      "subject",
			Files:        []string{"src/a.go"},
			LinesAdded:   3,
			LinesDeleted: 1,
		},
	}

	summary, err := analyzer.Analyze(
		models.RepoInfo{Path: "/repo"},
		commits,
		analyzer.Options{
			Last:     "7d",
			Author:   "Alice",
			Path:     "src/",
			NoMerges: true,
			NumStat:  true,
			Top:      10,
			Location: time.UTC,
			Now:      now,
		},
	)
	if err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}
	if summary.LastInput != "7d" {
		t.Errorf("LastInput = %q, want %q", summary.LastInput, "7d")
	}
	if summary.AuthorFilter != "Alice" {
		t.Errorf("AuthorFilter = %q, want %q", summary.AuthorFilter, "Alice")
	}
	if summary.PathFilter != "src/" {
		t.Errorf("PathFilter = %q, want %q", summary.PathFilter, "src/")
	}
	if !summary.NoMerges {
		t.Error("NoMerges = false, want true")
	}
	if !summary.NumStat {
		t.Error("NumStat = false, want true")
	}
}

func TestAnalyzeAuthorFilter(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	commits := []models.CommitRecord{
		{Hash: "h1", Author: "Alice Dev", Email: "alice@example.com", Date: mustRFC3339(t, "2026-01-01T00:00:00Z"), Files: []string{"a.go"}},
		{Hash: "h2", Author: "Bob Ops", Email: "bob@example.com", Date: mustRFC3339(t, "2026-01-02T00:00:00Z"), Files: []string{"b.go"}},
		{Hash: "h3", Author: "Malice", Email: "x@example.com", Date: mustRFC3339(t, "2026-01-03T00:00:00Z"), Files: []string{"c.go"}},
		{Hash: "h4", Author: "bob", Email: "Bob@Example.com", Date: mustRFC3339(t, "2026-01-04T00:00:00Z"), Files: []string{"d.go"}},
	}

	tests := []struct {
		name       string
		author     string
		wantTotal  int
		wantHashes []string
	}{
		{name: "substring on name is case-sensitive", author: "Alice", wantTotal: 1, wantHashes: []string{"h1"}},
		{name: "substring on email", author: "bob@example.com", wantTotal: 1, wantHashes: []string{"h2"}},
		{name: "case mismatch matches nothing", author: "ALICE", wantTotal: 0, wantHashes: nil},
		{name: "matches either raw name or raw email", author: "bob", wantTotal: 2, wantHashes: []string{"h4", "h2"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			summary, err := analyzer.Analyze(
				models.RepoInfo{Path: "/repo"},
				commits,
				analyzer.Options{Author: tt.author, Top: 100, Location: time.UTC, Now: now},
			)
			if err != nil {
				t.Fatalf("Analyze() error = %v", err)
			}
			if summary.TotalCommits != tt.wantTotal {
				t.Errorf("TotalCommits = %d, want %d", summary.TotalCommits, tt.wantTotal)
			}
			if summary.AuthorFilter != tt.author {
				t.Errorf("AuthorFilter = %q, want %q", summary.AuthorFilter, tt.author)
			}
			var gotHashes []string
			for _, c := range summary.RecentCommits {
				gotHashes = append(gotHashes, c.Hash)
			}
			if !reflect.DeepEqual(gotHashes, tt.wantHashes) {
				t.Errorf("RecentCommits hashes = %v, want %v", gotHashes, tt.wantHashes)
			}
		})
	}
}

func TestAnalyzeNoMergesExclusion(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	commits := []models.CommitRecord{
		{Hash: "h1", Author: "Alice", Email: "alice@example.com", Date: mustRFC3339(t, "2026-01-01T00:00:00Z"), Files: []string{"a.go"}, LinesAdded: 2, LinesDeleted: 1},
		{Hash: "h2", Author: "Bob", Email: "bob@example.com", Date: mustRFC3339(t, "2026-01-02T00:00:00Z"), IsMerge: true, Files: []string{"merge.go"}, LinesAdded: 50, LinesDeleted: 50},
		{Hash: "h3", Author: "Bob", Email: "bob@example.com", Date: mustRFC3339(t, "2026-01-03T00:00:00Z"), Files: []string{"b.md"}, LinesAdded: 1, LinesDeleted: 0},
		{Hash: "h4", Author: "Carol", Email: "carol@example.com", Date: mustRFC3339(t, "2026-01-04T00:00:00Z"), IsMerge: true, Files: []string{"merge2.go"}, LinesAdded: 7, LinesDeleted: 7},
	}

	t.Run("no-merges true excludes merges from all aggregates", func(t *testing.T) {
		summary, err := analyzer.Analyze(
			models.RepoInfo{Path: "/repo"},
			commits,
			analyzer.Options{NoMerges: true, NumStat: true, Top: 100, Location: time.UTC, Now: now},
		)
		if err != nil {
			t.Fatalf("Analyze() error = %v", err)
		}
		if !summary.NoMerges {
			t.Error("NoMerges = false, want true")
		}
		if summary.TotalCommits != 2 {
			t.Errorf("TotalCommits = %d, want 2", summary.TotalCommits)
		}
		wantAuthors := []models.AuthorActivity{
			{Name: "Alice", Email: "alice@example.com", CommitCount: 1},
			{Name: "Bob", Email: "bob@example.com", CommitCount: 1},
		}
		if !reflect.DeepEqual(summary.Authors, wantAuthors) {
			t.Errorf("Authors = %+v, want %+v", summary.Authors, wantAuthors)
		}
		if len(summary.RecentCommits) != 2 || summary.RecentCommits[0].Hash != "h3" || summary.RecentCommits[1].Hash != "h1" {
			t.Errorf("RecentCommits = %+v, want [h3, h1]", summary.RecentCommits)
		}
		if summary.LatestCommit == nil || summary.LatestCommit.Hash != "h3" {
			t.Errorf("LatestCommit = %+v, want h3", summary.LatestCommit)
		}
		if summary.LinesAdded != 3 || summary.LinesDeleted != 1 {
			t.Errorf("LinesAdded/Deleted = %d/%d, want 3/1", summary.LinesAdded, summary.LinesDeleted)
		}
		if got := timelineTotal(summary.Timeline); got != 2 {
			t.Errorf("timeline total = %d, want 2", got)
		}
		for _, ext := range summary.ExtensionDistribution {
			if ext.Extension == ".go" && ext.CommitCount != 1 {
				t.Errorf(".go CommitCount = %d, want 1", ext.CommitCount)
			}
		}
	})

	t.Run("no-merges false includes merges except line totals", func(t *testing.T) {
		summary, err := analyzer.Analyze(
			models.RepoInfo{Path: "/repo"},
			commits,
			analyzer.Options{NumStat: true, Top: 100, Location: time.UTC, Now: now},
		)
		if err != nil {
			t.Fatalf("Analyze() error = %v", err)
		}
		if summary.TotalCommits != 4 {
			t.Errorf("TotalCommits = %d, want 4", summary.TotalCommits)
		}
		wantAuthors := []models.AuthorActivity{
			{Name: "Bob", Email: "bob@example.com", CommitCount: 2},
			{Name: "Alice", Email: "alice@example.com", CommitCount: 1},
			{Name: "Carol", Email: "carol@example.com", CommitCount: 1},
		}
		if !reflect.DeepEqual(summary.Authors, wantAuthors) {
			t.Errorf("Authors = %+v, want %+v", summary.Authors, wantAuthors)
		}
		if len(summary.RecentCommits) != 4 || summary.RecentCommits[0].Hash != "h4" {
			t.Errorf("RecentCommits = %+v, want 4 entries starting h4", summary.RecentCommits)
		}
		if summary.LatestCommit == nil || summary.LatestCommit.Hash != "h4" {
			t.Errorf("LatestCommit = %+v, want h4", summary.LatestCommit)
		}
		mergedEntry := summary.RecentCommits[0]
		if !mergedEntry.IsMerge || mergedEntry.FileCount != 0 {
			t.Errorf("merge RecentCommits entry = %+v, want IsMerge true FileCount 0", mergedEntry)
		}
		if summary.LinesAdded != 3 || summary.LinesDeleted != 1 {
			t.Errorf("LinesAdded/Deleted = %d/%d, want 3/1", summary.LinesAdded, summary.LinesDeleted)
		}
		if got := timelineTotal(summary.Timeline); got != 4 {
			t.Errorf("timeline total = %d, want 4", got)
		}
	})
}

func TestAnalyzeNumStatTotals(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	commits := []models.CommitRecord{
		{Hash: "h1", Author: "Alice", Email: "alice@example.com", Date: mustRFC3339(t, "2026-01-01T00:00:00Z"), Files: []string{"a.go"}, LinesAdded: 10, LinesDeleted: 3},
		{Hash: "h2", Author: "Alice", Email: "alice@example.com", Date: mustRFC3339(t, "2026-01-02T00:00:00Z"), IsMerge: true, Files: []string{"m.go"}, LinesAdded: 100, LinesDeleted: 100},
		{Hash: "h3", Author: "Alice", Email: "alice@example.com", Date: mustRFC3339(t, "2026-01-03T00:00:00Z"), Files: []string{"b.go"}, LinesAdded: 5, LinesDeleted: 1},
	}

	t.Run("numstat enabled sums non-merge lines", func(t *testing.T) {
		summary, err := analyzer.Analyze(
			models.RepoInfo{Path: "/repo"},
			commits,
			analyzer.Options{NumStat: true, Top: 100, Location: time.UTC, Now: now},
		)
		if err != nil {
			t.Fatalf("Analyze() error = %v", err)
		}
		if summary.LinesAdded != 15 || summary.LinesDeleted != 4 {
			t.Errorf("LinesAdded/Deleted = %d/%d, want 15/4", summary.LinesAdded, summary.LinesDeleted)
		}
		if len(summary.RecentCommits) != 3 {
			t.Fatalf("len(RecentCommits) = %d, want 3", len(summary.RecentCommits))
		}
		wantLines := map[string][2]int{
			"h3": {5, 1},
			"h2": {0, 0},
			"h1": {10, 3},
		}
		for _, rc := range summary.RecentCommits {
			want := wantLines[rc.Hash]
			if rc.LinesAdded != want[0] || rc.LinesDeleted != want[1] {
				t.Errorf("RecentCommits[%s] lines = %d/%d, want %d/%d", rc.Hash, rc.LinesAdded, rc.LinesDeleted, want[0], want[1])
			}
		}
	})

	t.Run("numstat does not count merge lines even without no-merges", func(t *testing.T) {
		summary, err := analyzer.Analyze(
			models.RepoInfo{Path: "/repo"},
			[]models.CommitRecord{
				{Hash: "h1", Author: "Alice", Email: "alice@example.com", Date: mustRFC3339(t, "2026-01-01T00:00:00Z"), Files: []string{"a.go"}, LinesAdded: 4, LinesDeleted: 2},
				{Hash: "h2", Author: "Alice", Email: "alice@example.com", Date: mustRFC3339(t, "2026-01-02T00:00:00Z"), IsMerge: true, Files: []string{"m.go"}, LinesAdded: 99, LinesDeleted: 99},
			},
			analyzer.Options{NumStat: true, Top: 100, Location: time.UTC, Now: now},
		)
		if err != nil {
			t.Fatalf("Analyze() error = %v", err)
		}
		if summary.LinesAdded != 4 || summary.LinesDeleted != 2 {
			t.Errorf("LinesAdded/Deleted = %d/%d, want 4/2", summary.LinesAdded, summary.LinesDeleted)
		}
	})

	t.Run("numstat disabled reports zero lines", func(t *testing.T) {
		summary, err := analyzer.Analyze(
			models.RepoInfo{Path: "/repo"},
			commits,
			analyzer.Options{Top: 100, Location: time.UTC, Now: now},
		)
		if err != nil {
			t.Fatalf("Analyze() error = %v", err)
		}
		if summary.NumStat {
			t.Error("NumStat = true, want false")
		}
		if summary.LinesAdded != 0 || summary.LinesDeleted != 0 {
			t.Errorf("LinesAdded/Deleted = %d/%d, want 0/0", summary.LinesAdded, summary.LinesDeleted)
		}
		for _, rc := range summary.RecentCommits {
			if rc.LinesAdded != 0 || rc.LinesDeleted != 0 {
				t.Errorf("RecentCommits[%s] lines = %d/%d, want 0/0", rc.Hash, rc.LinesAdded, rc.LinesDeleted)
			}
		}
	})
}

func timelineTotal(tl models.ActivityTimeline) int {
	total := 0
	for _, b := range tl.Buckets {
		total += b.CommitCount
	}
	return total
}

func TestAnalyzeExtensionDistribution(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	commits := []models.CommitRecord{
		{
			Hash:    "m1",
			Author:  "Alice",
			Email:   "alice@example.com",
			Date:    mustRFC3339(t, "2026-01-01T00:00:00Z"),
			IsMerge: true,
			Files:   []string{"ignored.go"},
		},
		{
			Hash:   "c1",
			Author: "Alice",
			Email:  "alice@example.com",
			Date:   mustRFC3339(t, "2026-01-02T00:00:00Z"),
			Files:  []string{"a.go", "b.go", "a.go", "README.md", ".gitignore", "Makefile", "dir/.env"},
		},
		{
			Hash:   "c2",
			Author: "Bob",
			Email:  "bob@example.com",
			Date:   mustRFC3339(t, "2026-01-03T00:00:00Z"),
			Files:  []string{"b.go", "docs/guide.md"},
		},
		{
			Hash:   "c3",
			Author: "Bob",
			Email:  "bob@example.com",
			Date:   mustRFC3339(t, "2026-01-04T00:00:00Z"),
			Files:  []string{"README.md", "Makefile"},
		},
	}

	want := []models.ExtensionStat{
		{Extension: ".md", FileCount: 2, CommitCount: 3},
		{Extension: ".go", FileCount: 2, CommitCount: 2},
		{Extension: "(no ext)", FileCount: 1, CommitCount: 2},
		{Extension: ".env", FileCount: 1, CommitCount: 1},
		{Extension: ".gitignore", FileCount: 1, CommitCount: 1},
	}

	summary, err := analyzer.Analyze(
		models.RepoInfo{Path: "/repo"},
		commits,
		analyzer.Options{Top: 100, Location: time.UTC, Now: now},
	)
	if err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}
	if !reflect.DeepEqual(summary.ExtensionDistribution, want) {
		t.Errorf("ExtensionDistribution = %+v, want %+v", summary.ExtensionDistribution, want)
	}
}

func TestAnalyzeExtensionDistributionSortingAndTieBreakers(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	commits := []models.CommitRecord{
		{
			Hash:   "c1",
			Author: "Alice",
			Email:  "alice@example.com",
			Date:   mustRFC3339(t, "2026-01-01T00:00:00Z"),
			Files:  []string{"a.go", "b.go", "z.md"},
		},
		{
			Hash:   "c2",
			Author: "Alice",
			Email:  "alice@example.com",
			Date:   mustRFC3339(t, "2026-01-02T00:00:00Z"),
			Files:  []string{"c.md", "d.ts"},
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
	// .go: CommitCount 1, FileCount 2 (menang FileCount).
	// .md: CommitCount 2 (menang CommitCount).
	// .ts: CommitCount 1, FileCount 1.
	want := []models.ExtensionStat{
		{Extension: ".md", FileCount: 2, CommitCount: 2},
		{Extension: ".go", FileCount: 2, CommitCount: 1},
		{Extension: ".ts", FileCount: 1, CommitCount: 1},
	}
	if !reflect.DeepEqual(summary.ExtensionDistribution, want) {
		t.Errorf("ExtensionDistribution = %+v, want %+v", summary.ExtensionDistribution, want)
	}
}

func TestAnalyzeRecentCommits(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

	var commits []models.CommitRecord
	for i := 0; i < 12; i++ {
		commits = append(commits, models.CommitRecord{
			Hash:         fmt.Sprintf("hash-%02d-abcdef0123456789", i),
			Author:       "Alice",
			Email:        "alice@example.com",
			Date:         time.Date(2026, 1, 1+i, 0, 0, 0, 0, time.UTC),
			Subject:      fmt.Sprintf("subject %d", i),
			Files:        []string{"a.go", "b.go"},
			LinesAdded:   1,
			LinesDeleted: 1,
		})
	}
	commits = append(commits, models.CommitRecord{
		Hash:    "short",
		Author:  "Bob",
		Email:   "bob@example.com",
		Date:    time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC),
		IsMerge: true,
		Files:   []string{"ignored.go"},
	})

	summary, err := analyzer.Analyze(
		models.RepoInfo{Path: "/repo"},
		commits,
		analyzer.Options{NumStat: true, Top: 100, Location: time.UTC, Now: now},
	)
	if err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}
	if len(summary.RecentCommits) != 10 {
		t.Fatalf("len(RecentCommits) = %d, want 10", len(summary.RecentCommits))
	}
	first := summary.RecentCommits[0]
	if first.Hash != "short" {
		t.Errorf("RecentCommits[0].Hash = %q, want %q", first.Hash, "short")
	}
	if first.ShortHash != "short" {
		t.Errorf("ShortHash for short hash = %q, want %q", first.ShortHash, "short")
	}
	if first.FileCount != 0 {
		t.Errorf("FileCount for merge = %d, want 0", first.FileCount)
	}
	second := summary.RecentCommits[1]
	if second.ShortHash != "hash-11" {
		t.Errorf("ShortHash = %q, want %q", second.ShortHash, "hash-11")
	}
	if second.FileCount != 2 {
		t.Errorf("FileCount = %d, want 2", second.FileCount)
	}
	if second.LinesAdded != 1 || second.LinesDeleted != 1 {
		t.Errorf("lines = %d/%d, want 1/1", second.LinesAdded, second.LinesDeleted)
	}
	for i := 2; i < len(summary.RecentCommits); i++ {
		if summary.RecentCommits[i].Hash >= summary.RecentCommits[i-1].Hash {
			t.Errorf("RecentCommits not descending by date: %+v", summary.RecentCommits)
		}
	}
}

func TestAnalyzeRecentCommitsTieBreaker(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	date := "2026-01-01T12:00:00Z"
	commits := []models.CommitRecord{
		{Hash: "cccc", Author: "A", Email: "a@example.com", Date: mustRFC3339(t, date), Files: []string{"a.go"}},
		{Hash: "aaaa", Author: "A", Email: "a@example.com", Date: mustRFC3339(t, date), Files: []string{"a.go"}},
		{Hash: "bbbb", Author: "A", Email: "a@example.com", Date: mustRFC3339(t, date), Files: []string{"a.go"}},
	}

	summary, err := analyzer.Analyze(
		models.RepoInfo{Path: "/repo"},
		commits,
		analyzer.Options{Top: 100, Location: time.UTC, Now: now},
	)
	if err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}
	var got []string
	for _, c := range summary.RecentCommits {
		got = append(got, c.Hash)
	}
	want := []string{"aaaa", "bbbb", "cccc"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("RecentCommits hashes = %v, want %v", got, want)
	}
}

func TestAnalyzeTimelineGranularity(t *testing.T) {
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name        string
		commits     []models.CommitRecord
		opts        analyzer.Options
		granularity models.TimelineGranularity
	}{
		{
			name: "daily for range at most 31 days",
			commits: []models.CommitRecord{
				{Hash: "h1", Author: "A", Email: "a@example.com", Date: base, Files: []string{"a.go"}},
				{Hash: "h2", Author: "A", Email: "a@example.com", Date: base.Add(10 * 24 * time.Hour), Files: []string{"a.go"}},
			},
			opts:        analyzer.Options{Since: "2026-01-01", Until: "2026-01-31", Location: time.UTC, Now: now},
			granularity: models.GranularityDaily,
		},
		{
			name: "weekly for range above 31 days up to 180 days",
			commits: []models.CommitRecord{
				{Hash: "h1", Author: "A", Email: "a@example.com", Date: base, Files: []string{"a.go"}},
				{Hash: "h2", Author: "A", Email: "a@example.com", Date: base.Add(60 * 24 * time.Hour), Files: []string{"a.go"}},
			},
			opts:        analyzer.Options{Since: "2026-01-01", Until: "2026-06-29", Location: time.UTC, Now: now},
			granularity: models.GranularityWeekly,
		},
		{
			name: "monthly for range above 180 days",
			commits: []models.CommitRecord{
				{Hash: "h1", Author: "A", Email: "a@example.com", Date: base, Files: []string{"a.go"}},
				{Hash: "h2", Author: "A", Email: "a@example.com", Date: base.Add(200 * 24 * time.Hour), Files: []string{"a.go"}},
			},
			opts:        analyzer.Options{Since: "2026-01-01", Until: "2026-12-31", Location: time.UTC, Now: now},
			granularity: models.GranularityMonthly,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			summary, err := analyzer.Analyze(models.RepoInfo{Path: "/repo"}, tt.commits, tt.opts)
			if err != nil {
				t.Fatalf("Analyze() error = %v", err)
			}
			if summary.Timeline.Granularity != tt.granularity {
				t.Errorf("Granularity = %q, want %q", summary.Timeline.Granularity, tt.granularity)
			}
			if len(summary.Timeline.ByHour) != 24 {
				t.Errorf("len(ByHour) = %d, want 24", len(summary.Timeline.ByHour))
			}
			if len(summary.Timeline.ByDayOfWeek) != 7 {
				t.Errorf("len(ByDayOfWeek) = %d, want 7", len(summary.Timeline.ByDayOfWeek))
			}
		})
	}
}

func TestAnalyzeTimelineBucketsAndDistributions(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

	t.Run("daily buckets use original commit offset wall clock", func(t *testing.T) {
		commits := []models.CommitRecord{
			{Hash: "h1", Author: "A", Email: "a@example.com", Date: mustRFC3339(t, "2026-12-01T23:30:00-05:00"), Files: []string{"a.go"}},
			{Hash: "h2", Author: "A", Email: "a@example.com", Date: mustRFC3339(t, "2026-12-02T01:15:00+07:00"), Files: []string{"a.go"}},
			{Hash: "h3", Author: "A", Email: "a@example.com", Date: mustRFC3339(t, "2026-12-01T08:00:00Z"), Files: []string{"a.go"}},
		}
		summary, err := analyzer.Analyze(
			models.RepoInfo{Path: "/repo"},
			commits,
			analyzer.Options{Since: "2026-12-01", Until: "2026-12-15", Location: time.UTC, Now: now},
		)
		if err != nil {
			t.Fatalf("Analyze() error = %v", err)
		}
		wantBuckets := []models.TimeBucket{
			{Period: "2026-12-01", CommitCount: 2},
			{Period: "2026-12-02", CommitCount: 1},
		}
		if !reflect.DeepEqual(summary.Timeline.Buckets, wantBuckets) {
			t.Errorf("Buckets = %+v, want %+v", summary.Timeline.Buckets, wantBuckets)
		}
		if summary.Timeline.ByHour[23].CommitCount != 1 || summary.Timeline.ByHour[1].CommitCount != 1 || summary.Timeline.ByHour[8].CommitCount != 1 {
			t.Errorf("ByHour counts = %+v, want hour 23=1, hour 1=1, hour 8=1", summary.Timeline.ByHour)
		}
		if summary.Timeline.ByDayOfWeek[2].Day != "Rabu" || summary.Timeline.ByDayOfWeek[2].CommitCount != 1 {
			t.Errorf("ByDayOfWeek[2] = %+v, want Wednesday with 1 commit", summary.Timeline.ByDayOfWeek[2])
		}
	})

	t.Run("weekly ISO bucket labels and monthly buckets", func(t *testing.T) {
		weeklyCommits := []models.CommitRecord{
			{Hash: "w1", Author: "A", Email: "a@example.com", Date: mustRFC3339(t, "2026-01-05T10:00:00Z"), Files: []string{"a.go"}},
			{Hash: "w2", Author: "A", Email: "a@example.com", Date: mustRFC3339(t, "2026-02-10T10:00:00Z"), Files: []string{"a.go"}},
		}
		summary, err := analyzer.Analyze(
			models.RepoInfo{Path: "/repo"},
			weeklyCommits,
			analyzer.Options{Since: "2026-01-01", Until: "2026-03-01", Location: time.UTC, Now: now},
		)
		if err != nil {
			t.Fatalf("Analyze() error = %v", err)
		}
		wantWeekly := []models.TimeBucket{
			{Period: "2026-W02", CommitCount: 1},
			{Period: "2026-W07", CommitCount: 1},
		}
		if !reflect.DeepEqual(summary.Timeline.Buckets, wantWeekly) {
			t.Errorf("weekly Buckets = %+v, want %+v", summary.Timeline.Buckets, wantWeekly)
		}

		monthlyCommits := []models.CommitRecord{
			{Hash: "m1", Author: "A", Email: "a@example.com", Date: mustRFC3339(t, "2026-01-05T10:00:00Z"), Files: []string{"a.go"}},
			{Hash: "m2", Author: "A", Email: "a@example.com", Date: mustRFC3339(t, "2026-01-20T10:00:00Z"), Files: []string{"a.go"}},
			{Hash: "m3", Author: "A", Email: "a@example.com", Date: mustRFC3339(t, "2026-03-05T10:00:00Z"), Files: []string{"a.go"}},
		}
		summary, err = analyzer.Analyze(
			models.RepoInfo{Path: "/repo"},
			monthlyCommits,
			analyzer.Options{Since: "2026-01-01", Until: "2026-12-31", Location: time.UTC, Now: now},
		)
		if err != nil {
			t.Fatalf("Analyze() error = %v", err)
		}
		wantMonthly := []models.TimeBucket{
			{Period: "2026-01", CommitCount: 2},
			{Period: "2026-03", CommitCount: 1},
		}
		if !reflect.DeepEqual(summary.Timeline.Buckets, wantMonthly) {
			t.Errorf("monthly Buckets = %+v, want %+v", summary.Timeline.Buckets, wantMonthly)
		}
	})

	t.Run("percentages and complete fixed distributions", func(t *testing.T) {
		commits := []models.CommitRecord{
			{Hash: "p1", Author: "A", Email: "a@example.com", Date: mustRFC3339(t, "2026-12-01T08:00:00Z"), Files: []string{"a.go"}},
			{Hash: "p2", Author: "A", Email: "a@example.com", Date: mustRFC3339(t, "2026-12-01T08:00:00Z"), Files: []string{"a.go"}},
			{Hash: "p3", Author: "A", Email: "a@example.com", Date: mustRFC3339(t, "2026-12-02T08:00:00Z"), Files: []string{"a.go"}},
			{Hash: "p4", Author: "A", Email: "a@example.com", Date: mustRFC3339(t, "2026-12-03T08:00:00Z"), Files: []string{"a.go"}},
		}
		summary, err := analyzer.Analyze(
			models.RepoInfo{Path: "/repo"},
			commits,
			analyzer.Options{Since: "2026-12-01", Until: "2026-12-15", Location: time.UTC, Now: now},
		)
		if err != nil {
			t.Fatalf("Analyze() error = %v", err)
		}
		if len(summary.Timeline.ByHour) != 24 {
			t.Fatalf("len(ByHour) = %d, want 24", len(summary.Timeline.ByHour))
		}
		if summary.Timeline.ByHour[8].CommitCount != 4 || summary.Timeline.ByHour[8].Percent != 100 {
			t.Errorf("ByHour[8] = %+v, want count 4 percent 100", summary.Timeline.ByHour[8])
		}
		if summary.Timeline.ByHour[0].Hour != 0 || summary.Timeline.ByHour[23].Hour != 23 {
			t.Errorf("ByHour hours not filled 0..23: %+v", summary.Timeline.ByHour)
		}
		if len(summary.Timeline.ByDayOfWeek) != 7 {
			t.Fatalf("len(ByDayOfWeek) = %d, want 7", len(summary.Timeline.ByDayOfWeek))
		}
		wantDays := []struct {
			day   string
			count int
		}{
			{"Senin", 0},
			{"Selasa", 2},
			{"Rabu", 1},
			{"Kamis", 1},
			{"Jumat", 0},
			{"Sabtu", 0},
			{"Minggu", 0},
		}
		for i, want := range wantDays {
			got := summary.Timeline.ByDayOfWeek[i]
			if got.Day != want.day || got.CommitCount != want.count {
				t.Errorf("ByDayOfWeek[%d] = %+v, want day %q count %d", i, got, want.day, want.count)
			}
			if want.count > 0 && got.Percent != float64(want.count)*100/4 {
				t.Errorf("ByDayOfWeek[%d].Percent = %v, want %v", i, got.Percent, float64(want.count)*100/4)
			}
		}
	})
}

func TestAnalyzeEmptyResultsNonNilSlices(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		commits []models.CommitRecord
		opts    analyzer.Options
	}{
		{
			name:    "nil commits",
			commits: nil,
			opts:    analyzer.Options{Location: time.UTC, Now: now, NumStat: true},
		},
		{
			name:    "filter matches nothing",
			commits: []models.CommitRecord{{Hash: "h1", Author: "A", Email: "a@example.com", Date: mustRFC3339(t, "2026-01-01T00:00:00Z"), Files: []string{"a.go"}}},
			opts:    analyzer.Options{Since: "2026-12-01", Until: "2026-12-02", Location: time.UTC, Now: now, NumStat: true},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			summary, err := analyzer.Analyze(models.RepoInfo{Path: "/repo"}, tt.commits, tt.opts)
			if err != nil {
				t.Fatalf("Analyze() error = %v", err)
			}
			if summary.TotalCommits != 0 || summary.LinesAdded != 0 || summary.LinesDeleted != 0 {
				t.Errorf("TotalCommits/Lines = %d/%d/%d, want 0/0/0", summary.TotalCommits, summary.LinesAdded, summary.LinesDeleted)
			}
			if summary.Authors == nil || len(summary.Authors) != 0 {
				t.Errorf("Authors = %#v, want non-nil empty slice", summary.Authors)
			}
			if summary.TopFiles == nil || len(summary.TopFiles) != 0 {
				t.Errorf("TopFiles = %#v, want non-nil empty slice", summary.TopFiles)
			}
			if summary.ExtensionDistribution == nil || len(summary.ExtensionDistribution) != 0 {
				t.Errorf("ExtensionDistribution = %#v, want non-nil empty slice", summary.ExtensionDistribution)
			}
			if summary.RecentCommits == nil || len(summary.RecentCommits) != 0 {
				t.Errorf("RecentCommits = %#v, want non-nil empty slice", summary.RecentCommits)
			}
			if summary.Timeline.Buckets == nil || len(summary.Timeline.Buckets) != 0 {
				t.Errorf("Timeline.Buckets = %#v, want non-nil empty slice", summary.Timeline.Buckets)
			}
			if summary.Timeline.ByHour == nil || len(summary.Timeline.ByHour) != 24 {
				t.Errorf("Timeline.ByHour = %#v, want non-nil 24 entries", summary.Timeline.ByHour)
			}
			if summary.Timeline.ByDayOfWeek == nil || len(summary.Timeline.ByDayOfWeek) != 7 {
				t.Errorf("Timeline.ByDayOfWeek = %#v, want non-nil 7 entries", summary.Timeline.ByDayOfWeek)
			}
		})
	}
}
