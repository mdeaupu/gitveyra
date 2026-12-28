package formatter

import (
	"bytes"
	"errors"
	"io"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/mdeaupu/gitveyra/internal/models"
)

func sampleSummary() models.ActivitySummary {
	wib := time.FixedZone("WIB", 7*60*60)
	since := time.Date(2026, 12, 1, 0, 0, 0, 0, wib)
	until := time.Date(2027, 1, 1, 0, 0, 0, 0, wib)
	latestDate := time.Date(2026, 12, 20, 9, 30, 0, 0, wib)

	return models.ActivitySummary{
		Repo: models.RepoInfo{
			Path:    `D:\Projects\demo`,
			Branch:  "main",
			HeadOID: "0123456789abcdef0123456789abcdef01234567",
			IsDirty: true,
			Changes: []string{"M internal/app.go", "?? notes.txt"},
		},
		TotalCommits: 12,
		Since:        &since,
		Until:        &until,
		SinceInput:   "2026-12-01",
		UntilInput:   "2026-12-31",
		Authors: []models.AuthorActivity{
			{Name: "Alice", Email: "alice@example.com", CommitCount: 7},
			{Name: "Bob", Email: "bob@example.com", CommitCount: 5},
		},
		TopFiles: []models.FileChangeFrequency{
			{Path: "internal/app.go", ChangeCount: 4},
			{Path: "README.md", ChangeCount: 2},
		},
		LatestCommit: &models.CommitRecord{
			Hash:    "0123456789abcdef0123456789abcdef01234567",
			Author:  "Alice",
			Email:   "alice@example.com",
			Date:    latestDate,
			Subject: "Tambahkan ringkasan",
			IsMerge: false,
		},
		GeneratedAt: time.Date(2026, 12, 28, 10, 15, 0, 0, wib),
	}
}

type renderFunc func(io.Writer, models.ActivitySummary) error

func render(t *testing.T, fn renderFunc, s models.ActivitySummary) string {
	t.Helper()
	var buf bytes.Buffer
	if err := fn(&buf, s); err != nil {
		t.Fatalf("formatter error: %v", err)
	}
	return buf.String()
}

func allRenderers() map[string]renderFunc {
	return map[string]renderFunc{
		"Summary":  Summary,
		"Activity": Activity,
		"Markdown": Markdown,
	}
}

func TestSummaryOutput(t *testing.T) {
	s := sampleSummary()
	out := render(t, Summary, s)

	for _, want := range []string{
		"[WARN]",
		`D:\Projects\demo`,
		"main",
		"dirty (2 perubahan)",
		"--since 2026-12-01",
		"--until 2026-12-31",
		"2026-12-01 00:00:00 +07:00",
		"2027-01-01 00:00:00 +07:00",
		"Total commit  : 12",
		"2 author",
		"internal/app.go (4 perubahan)",
		"README.md (2 perubahan)",
		"0123456",
		"Tambahkan ringkasan",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("Summary output missing %q\noutput:\n%s", want, out)
		}
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "Working tree") && strings.Contains(line, "clean") {
			t.Errorf("dirty repo must not be reported as clean: %q", line)
		}
	}
}

func TestActivityOutput(t *testing.T) {
	s := sampleSummary()
	out := render(t, Activity, s)

	for _, want := range []string{
		"[WARN]",
		"Author (2):",
		"1. Alice <alice@example.com> - 7 commit",
		"2. Bob <bob@example.com> - 5 commit",
		"File sering berubah (2):",
		"1. internal/app.go - 4 perubahan",
		"2. README.md - 2 perubahan",
		"Commit terbaru:",
		"Subjek  : Tambahkan ringkasan",
		"Perubahan working tree (2):",
		"M internal/app.go",
		"?? notes.txt",
		"bukan ukuran kualitas kode",
		"merge commit dihitung",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("Activity output missing %q\noutput:\n%s", want, out)
		}
	}
}

func TestMarkdownOutput(t *testing.T) {
	s := sampleSummary()
	out := render(t, Markdown, s)

	for _, want := range []string{
		"# Laporan Aktivitas Repository GitVeyra",
		"| Alice | alice@example.com | 7 |",
		"| 1 | internal/app.go | 4 |",
		"2026-12-28 10:15:00 +07:00",
		"2026-12-28 03:15:00 UTC",
		"2026-12-01 00:00:00 +07:00",
		"2026-11-30 17:00:00 UTC",
		"2027-01-01 00:00:00 +07:00",
		"2026-12-31 17:00:00 UTC",
		"merge commit dihitung dalam total commit dan aktivitas author, tetapi dikecualikan dari frekuensi perubahan file",
		"BR-GV-12",
		"BR-GV-14",
		"bukan ukuran kualitas kode",
		"[since, until)",
		"0123456789abcdef0123456789abcdef01234567",
		"Tambahkan ringkasan",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("Markdown output missing %q\noutput:\n%s", want, out)
		}
	}
}

func TestNoANSIEscapeOrRawControlCharacters(t *testing.T) {
	s := sampleSummary()
	s.Authors[0].Name = "Evil\x1b[31mRed\x1b[0m"
	s.Authors[0].Email = "evil\r\n@example.com"
	s.TopFiles[0].Path = "src/bad\x1b[2Jpath.go"
	s.LatestCommit.Subject = "Judul\x1b[31m merah\nbaris dua\x07"
	s.Repo.Changes = []string{"M file\x1b[0m.txt"}

	ansiPattern := regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)

	for name, fn := range allRenderers() {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := fn(&buf, s); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			out := buf.String()
			if ansiPattern.MatchString(out) {
				t.Errorf("output contains raw ANSI escape sequence: %q", out)
			}
			for i, r := range out {
				if r == '\n' {
					continue
				}
				if unicode.IsControl(r) {
					t.Errorf("output contains raw control character %q at byte %d: %q", r, i, out)
				}
			}
			// Summary hanya menampilkan jumlah author, bukan nama/email author.
			wantValues := []string{`Judul\x1b[31m merah\nbaris dua\x07`, `src/bad\x1b[2Jpath.go`}
			if name != "Summary" {
				wantValues = append(wantValues, `Evil\x1b[31mRed\x1b[0m`, `evil\r\n@example.com`)
			}
			for _, want := range wantValues {
				if !strings.Contains(out, want) {
					t.Errorf("output missing sanitized value %q\noutput:\n%s", want, out)
				}
			}
		})
	}
}

func TestMarkdownEscapesPipeAndNewlineInTables(t *testing.T) {
	s := sampleSummary()
	s.Authors[0].Name = "Alice | Admin"
	s.Authors[0].Email = "alice|@example.com"
	s.Authors[1].Name = "Bob\nLineTwo"
	s.TopFiles[0].Path = "dir/a|b.go"
	s.TopFiles[1].Path = "dir/c\nd.go"
	s.Repo.Branch = "main|dev"
	s.LatestCommit.Subject = "pesan | dengan pipa"

	out := render(t, Markdown, s)

	for _, want := range []string{
		`| 1 | Alice \| Admin | alice\|@example.com | 7 |`,
		`| 2 | Bob\nLineTwo | bob@example.com | 5 |`,
		`| 1 | dir/a\|b.go | 4 |`,
		`| 2 | dir/c\nd.go | 2 |`,
		`main\|dev`,
		`pesan \| dengan pipa`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("Markdown output missing escaped value %q\noutput:\n%s", want, out)
		}
	}

	// Semua baris tabel author harus memiliki jumlah pemisah sel yang konsisten.
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "| 1 | Alice") {
			unescaped := strings.ReplaceAll(line, `\|`, "")
			if strings.Count(unescaped, "|") != 5 {
				t.Errorf("author table row has broken cell count: %q", line)
			}
		}
	}
}

func TestEmptyAndUnbornRepository(t *testing.T) {
	wib := time.FixedZone("WIB", 7*60*60)
	s := models.ActivitySummary{
		Repo: models.RepoInfo{
			Path:   `D:\Projects\empty`,
			Branch: "main",
			Unborn: true,
		},
		Authors:     []models.AuthorActivity{},
		TopFiles:    []models.FileChangeFrequency{},
		GeneratedAt: time.Date(2026, 12, 28, 10, 15, 0, 0, wib),
	}

	for name, fn := range allRenderers() {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := fn(&buf, s); err != nil {
				t.Fatalf("empty repo should not error: %v", err)
			}
			out := buf.String()
			if !strings.Contains(out, "unborn") {
				t.Errorf("output should explain unborn HEAD:\n%s", out)
			}
			if !strings.Contains(out, "belum memiliki commit") {
				t.Errorf("output should be informative about empty history:\n%s", out)
			}
		})
	}

	out := render(t, Summary, s)
	if !strings.Contains(out, "[INFO]") {
		t.Errorf("empty repository summary should use [INFO], got:\n%s", out)
	}
	if !strings.Contains(out, "main (unborn)") {
		t.Errorf("summary should mark unborn branch, got:\n%s", out)
	}
}

func TestFilterWithoutResultsIsInformative(t *testing.T) {
	s := models.ActivitySummary{
		Repo: models.RepoInfo{
			Path:    `D:\Projects\demo`,
			Branch:  "main",
			HeadOID: "0123456789abcdef0123456789abcdef01234567",
		},
		SinceInput: "2026-01-01",
		UntilInput: "2026-01-31",
		Authors:    []models.AuthorActivity{},
		TopFiles:   []models.FileChangeFrequency{},
	}
	for name, fn := range allRenderers() {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := fn(&buf, s); err != nil {
				t.Fatalf("filter without results should not error: %v", err)
			}
			out := buf.String()
			if !strings.Contains(out, "Tidak ada commit dalam rentang filter") {
				t.Errorf("output should explain empty filter result:\n%s", out)
			}
		})
	}
}

func TestDetachedHEADLabel(t *testing.T) {
	s := sampleSummary()
	s.Repo.Detached = true
	s.Repo.Branch = ""
	out := render(t, Summary, s)
	if !strings.Contains(out, "detached @ 0123456") {
		t.Errorf("summary should mark detached HEAD, got:\n%s", out)
	}
}

func TestDisclaimerAndMergePolicyAlwaysPresent(t *testing.T) {
	for _, s := range []models.ActivitySummary{sampleSummary(), {}} {
		for name, fn := range allRenderers() {
			t.Run(name, func(t *testing.T) {
				var buf bytes.Buffer
				if err := fn(&buf, s); err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				out := buf.String()
				if !strings.Contains(out, "bukan ukuran kualitas kode") {
					t.Errorf("missing interpretation disclaimer:\n%s", out)
				}
				if !strings.Contains(out, "dikecualikan dari frekuensi perubahan file") {
					t.Errorf("missing merge policy:\n%s", out)
				}
				if !strings.Contains(out, "BR-GV-12") || !strings.Contains(out, "BR-GV-14") {
					t.Errorf("missing business rule references:\n%s", out)
				}
			})
		}
	}
}

func TestConsistencyAcrossOutputs(t *testing.T) {
	s := sampleSummary()
	outputs := map[string]string{
		"Summary":  render(t, Summary, s),
		"Activity": render(t, Activity, s),
		"Markdown": render(t, Markdown, s),
	}
	for name, out := range outputs {
		for _, want := range []string{
			`D:\Projects\demo`,
			"main",
			"internal/app.go",
			"README.md",
			"Alice",
			"alice@example.com",
			"0123456",
			"Tambahkan ringkasan",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("%s output missing consistent value %q\noutput:\n%s", name, want, out)
			}
		}
	}
	for _, want := range []string{"dirty (2 perubahan)", "| Total commit | 12 |"} {
		if !strings.Contains(outputs["Markdown"], want) {
			t.Errorf("Markdown output missing %q\noutput:\n%s", want, outputs["Markdown"])
		}
	}
}

type failingWriter struct{}

func (failingWriter) Write(p []byte) (int, error) {
	return 0, errors.New("write failed")
}

func TestFormatterPropagatesWriteErrors(t *testing.T) {
	s := sampleSummary()
	if err := Summary(failingWriter{}, s); err == nil {
		t.Error("Summary should return writer error")
	}
	if err := Activity(failingWriter{}, s); err == nil {
		t.Error("Activity should return writer error")
	}
	if err := Markdown(failingWriter{}, s); err == nil {
		t.Error("Markdown should return writer error")
	}
}
