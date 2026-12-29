package formatter

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/mdeaupu/gitveyra/internal/models"
)

func renderWithOptions(t *testing.T, fn func(io.Writer, models.ActivitySummary, RenderOptions) error, s models.ActivitySummary, opts RenderOptions) string {
	t.Helper()
	var buf bytes.Buffer
	if err := fn(&buf, s, opts); err != nil {
		t.Fatalf("formatter error: %v", err)
	}
	return buf.String()
}

func containsAny(s string, chars ...string) bool {
	for _, c := range chars {
		if strings.Contains(s, c) {
			return true
		}
	}
	return false
}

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
		NumStat:      true,
		LinesAdded:   18,
		LinesDeleted: 4,
		ExtensionDistribution: []models.ExtensionStat{
			{Extension: ".go", FileCount: 3, CommitCount: 6},
			{Extension: "(no ext)", FileCount: 1, CommitCount: 1},
			{Extension: ".gitignore", FileCount: 1, CommitCount: 1},
		},
		RecentCommits: []models.CommitSummary{
			{
				Hash:       "0123456789abcdef0123456789abcdef01234567",
				ShortHash:  "0123456",
				Author:     "Alice",
				Email:      "alice@example.com",
				Date:       latestDate,
				Subject:    "Tambahkan ringkasan",
				FileCount:  1,
				LinesAdded: 10, LinesDeleted: 2,
			},
			{
				Hash:       "fedcba9876543210fedcba9876543210fedcba98",
				ShortHash:  "fedcba9",
				Author:     "Bob",
				Email:      "bob@example.com",
				Date:       time.Date(2026, 12, 19, 8, 0, 0, 0, wib),
				Subject:    "Gabungkan cabang",
				IsMerge:    true,
				FileCount:  0,
				LinesAdded: 0, LinesDeleted: 0,
			},
		},
		Timeline: models.ActivityTimeline{
			Granularity: models.GranularityDaily,
			Buckets: []models.TimeBucket{
				{Period: "2026-12-10", CommitCount: 8},
				{Period: "2026-12-20", CommitCount: 4},
			},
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
		"GitVeyra tidak membaca isi file untuk analisis",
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
				if strings.Contains(out, "BR-GV-") || strings.Contains(out, "MVP") {
					t.Errorf("output should not expose internal rule codes or MVP wording:\n%s", out)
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

func TestResolveColorPrecedence(t *testing.T) {
	tests := []struct {
		name       string
		opts       RenderOptions
		isTTY      bool
		noColorEnv string
		termEnv    string
		want       bool
	}{
		{"json always disables color even with ColorAlways", RenderOptions{Format: FormatJSON, Color: ColorAlways}, true, "", "xterm-256color", false},
		{"markdown always disables color even with ColorAlways", RenderOptions{Format: FormatMarkdown, Color: ColorAlways}, true, "", "xterm-256color", false},
		{"json disables color with auto tty", RenderOptions{Format: FormatJSON, Color: ColorAuto}, true, "", "xterm-256color", false},
		{"plain disables color", RenderOptions{Format: FormatTable, Color: ColorAlways, Plain: true}, true, "", "xterm-256color", false},
		{"plain wins over always", RenderOptions{Format: FormatTable, Color: ColorAlways, Plain: true}, true, "", "dumb", false},
		{"color never disables color", RenderOptions{Format: FormatTable, Color: ColorNever}, true, "", "xterm-256color", false},
		{"color never wins over tty", RenderOptions{Format: FormatTable, Color: ColorNever}, true, "", "xterm-256color", false},
		{"color always enables even without tty", RenderOptions{Format: FormatTable, Color: ColorAlways}, false, "1", "dumb", true},
		{"NO_COLOR disables auto", RenderOptions{Format: FormatTable, Color: ColorAuto}, true, "1", "xterm-256color", false},
		{"NO_COLOR disables before dumb/tty", RenderOptions{Format: FormatTable, Color: ColorAuto}, false, "0", "xterm-256color", false},
		{"TERM dumb disables auto tty", RenderOptions{Format: FormatTable, Color: ColorAuto}, true, "", "dumb", false},
		{"auto non-tty disables", RenderOptions{Format: FormatTable, Color: ColorAuto}, false, "", "xterm-256color", false},
		{"auto tty enables", RenderOptions{Format: FormatTable, Color: ColorAuto}, true, "", "xterm-256color", true},
		{"default zero options auto non-tty", RenderOptions{}, false, "", "xterm-256color", false},
		{"auto tty with empty TERM enables", RenderOptions{Format: FormatTable, Color: ColorAuto}, true, "", "", true},
		{"auto tty with unknown term enables", RenderOptions{Format: FormatTable, Color: ColorAuto}, true, "", "xterm", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ResolveColor(tt.opts, tt.isTTY, tt.noColorEnv, tt.termEnv); got != tt.want {
				t.Errorf("ResolveColor(%+v, tty=%v, NO_COLOR=%q, TERM=%q) = %v, want %v",
					tt.opts, tt.isTTY, tt.noColorEnv, tt.termEnv, got, tt.want)
			}
		})
	}
}

func TestTableDefaultPlainASCIIFreeOfANSI(t *testing.T) {
	s := sampleSummary()
	variants := map[string]RenderOptions{
		"default":       {Format: FormatTable},
		"plain":         {Format: FormatTable, Plain: true},
		"plain-ascii":   {Format: FormatTable, Plain: true, ASCII: true},
		"ascii":         {Format: FormatTable, ASCII: true, Color: ColorAuto},
		"color-never":   {Format: FormatTable, Color: ColorNever, UseColor: false},
		"plain-color":   {Format: FormatTable, Plain: true, Color: ColorAlways, UseColor: true},
		"json-markdown": {Format: FormatTable, UseColor: false},
	}

	for name, opts := range variants {
		t.Run(name, func(t *testing.T) {
			for _, fnName := range []string{"summary", "activity"} {
				var out string
				if fnName == "summary" {
					out = renderWithOptions(t, SummaryWithOptions, s, opts)
				} else {
					out = renderWithOptions(t, ActivityWithOptions, s, opts)
				}
				if strings.Contains(out, "\x1b") {
					t.Errorf("%s/%s output contains ANSI escape", name, fnName)
				}
				// ASCII/plain harus bebas karakter blok Unicode.
				if opts.ASCII || opts.Plain {
					if containsAny(out, "█", "▓", "░", "▁", "▂", "▃", "▄", "▅", "▆", "▇", "▏", "▎", "▍", "▌", "▋", "▊", "▉", "─", "│", "━") {
						t.Errorf("%s/%s plain/ascii output contains unicode block glyphs:\n%s", name, fnName, out)
					}
				}
			}
		})
	}
}

func TestTableColorUsesControlledANSIAndKeepsLabels(t *testing.T) {
	s := sampleSummary()
	opts := RenderOptions{Format: FormatTable, Color: ColorAlways, UseColor: true}

	summaryOut := renderWithOptions(t, SummaryWithOptions, s, opts)
	activityOut := renderWithOptions(t, ActivityWithOptions, s, opts)

	ansiPattern := regexp.MustCompile(`\x1b\[[0-9;]*m`)
	for name, out := range map[string]string{"summary": summaryOut, "activity": activityOut} {
		if !strings.Contains(out, "\x1b[") {
			t.Errorf("%s with UseColor=true should emit ANSI color codes", name)
		}
		// Hanya SGR (warna) yang boleh muncul; tidak boleh escape non-SGR.
		stripped := ansiPattern.ReplaceAllString(out, "")
		if strings.Contains(stripped, "\x1b") {
			t.Errorf("%s contains unexpected non-SGR escape: %q", name, stripped)
		}
		if name == "summary" {
			if !strings.Contains(stripped, "[WARN]") {
				t.Errorf("summary colored output must still contain [WARN] label:\n%s", stripped)
			}
			if !strings.Contains(stripped, "[INFO]") {
				t.Errorf("summary colored output must still contain [INFO] label:\n%s", stripped)
			}
		}
	}

	// Rebuild plain (stripped) must equal non-colored rendering modulo layout.
	plainSummary := ansiPattern.ReplaceAllString(summaryOut, "")
	baseSummary := renderWithOptions(t, SummaryWithOptions, s, RenderOptions{Format: FormatTable})
	if plainSummary != baseSummary {
		t.Errorf("stripped colored summary should match plain summary\ncolored:\n%s\nplain:\n%s", plainSummary, baseSummary)
	}
}

func TestSmartTruncatePathKeepsExtension(t *testing.T) {
	longPath := "src/very/deep/nested/directory/structure/with/many/segments/controller/handler_test.go"
	got := truncatePath(longPath, 32)
	if len([]rune(got)) > 32 {
		t.Errorf("truncatePath(%q, 32) = %q, rune width %d > 32", longPath, got, len([]rune(got)))
	}
	if !strings.HasSuffix(got, ".go") {
		t.Errorf("truncatePath should preserve extension, got %q", got)
	}
	if !strings.Contains(got, "…") {
		t.Errorf("truncatePath should use ellipsis marker, got %q", got)
	}

	// Path pendek tidak perlu dipotong.
	short := "internal/app.go"
	if got := truncatePath(short, 40); got != short {
		t.Errorf("truncatePath(%q, 40) = %q, want unchanged", short, got)
	}

	// Path panjang tanpa ekstensi tetap dipotong dari tengah.
	noExt := "folder/with/a/very/long/name/without/any/extension/at/all"
	gotNoExt := truncatePath(noExt, 20)
	if len([]rune(gotNoExt)) > 20 {
		t.Errorf("truncatePath without ext = %q, width %d > 20", gotNoExt, len([]rune(gotNoExt)))
	}
}

func TestSanitizeNeutralizesMetadataANSIInExtendedSections(t *testing.T) {
	s := sampleSummary()
	s.RecentCommits[0].Author = "Mallory\x1b[31m"
	s.RecentCommits[0].Subject = "subjek\x1b[0m jahat\tbaris\nbaru"
	s.ExtensionDistribution[0].Extension = ".g\x1bo"
	s.Timeline.Buckets[0].Period = "2026-12-10\x1b[2J"
	s.AuthorFilter = "anon\x1b[0m"
	s.PathFilter = "src/\x1b[31m"
	s.LastInput = "7d\x1b[0m"

	ansiPattern := regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)
	checks := map[string]func() string{
		"summary-table": func() string {
			return renderWithOptions(t, SummaryWithOptions, s, RenderOptions{Format: FormatTable})
		},
		"activity-table": func() string {
			return renderWithOptions(t, ActivityWithOptions, s, RenderOptions{Format: FormatTable})
		},
		"json": func() string { return renderWithOptions(t, RenderJSON, s, RenderOptions{Format: FormatJSON}) },
		"markdown": func() string {
			return renderWithOptions(t, MarkdownWithOptions, s, RenderOptions{Format: FormatMarkdown})
		},
	}
	for name, build := range checks {
		out := build()
		if ansiPattern.MatchString(out) {
			t.Errorf("%s output leaks raw ANSI escape: %q", name, out)
		}
		for i, r := range out {
			if r == '\n' {
				continue
			}
			if unicode.IsControl(r) {
				t.Errorf("%s output contains raw control char %q at %d", name, r, i)
			}
		}
	}
}

func TestJSONOutputContract(t *testing.T) {
	s := sampleSummary()
	opts := RenderOptions{Format: FormatJSON, Color: ColorAlways, UseColor: true}

	first := renderWithOptions(t, RenderJSON, s, opts)
	second := renderWithOptions(t, RenderJSON, s, opts)
	if first != second {
		t.Error("JSON output is not deterministic across two calls")
	}
	if strings.Contains(first, "\x1b") {
		t.Errorf("JSON output must not contain ANSI:\n%s", first)
	}

	var raw map[string]any
	if err := json.Unmarshal([]byte(first), &raw); err != nil {
		t.Fatalf("JSON output invalid: %v\n%s", err, first)
	}
	if got := raw["schema_version"]; got != "1.0" {
		t.Errorf("schema_version = %v, want 1.0", got)
	}

	var doc struct {
		SchemaVersion string `json:"schema_version"`
		Filters       struct {
			Since    string `json:"since"`
			Until    string `json:"until"`
			Last     string `json:"last"`
			Author   string `json:"author"`
			Path     string `json:"path"`
			NoMerges bool   `json:"no_merges"`
			NumStat  bool   `json:"numstat"`
		} `json:"filters"`
		Summary struct {
			TotalCommits          int                          `json:"total_commits"`
			Authors               []models.AuthorActivity      `json:"authors"`
			TopFiles              []models.FileChangeFrequency `json:"top_files"`
			ExtensionDistribution []models.ExtensionStat       `json:"extension_distribution"`
			RecentCommits         []models.CommitSummary       `json:"recent_commits"`
			LinesAdded            int                          `json:"lines_added"`
			LinesDeleted          int                          `json:"lines_deleted"`
		} `json:"summary"`
	}
	if err := json.Unmarshal([]byte(first), &doc); err != nil {
		t.Fatalf("unmarshal structured JSON: %v\n%s", err, first)
	}
	if doc.Filters.Since != "2026-12-01" || doc.Filters.Until != "2026-12-31" {
		t.Errorf("filters since/until = %q/%q", doc.Filters.Since, doc.Filters.Until)
	}
	if !doc.Filters.NumStat {
		t.Error("filters.numstat should be true")
	}
	if doc.Summary.TotalCommits != 12 {
		t.Errorf("summary.total_commits = %d, want 12", doc.Summary.TotalCommits)
	}
	if len(doc.Summary.Authors) != 2 || len(doc.Summary.RecentCommits) != 2 {
		t.Errorf("authors/recent counts unexpected: %d/%d", len(doc.Summary.Authors), len(doc.Summary.RecentCommits))
	}
	if doc.Summary.LinesAdded != 18 || doc.Summary.LinesDeleted != 4 {
		t.Errorf("line totals = %d/%d, want 18/4", doc.Summary.LinesAdded, doc.Summary.LinesDeleted)
	}
}

func TestJSONEmptySlicesAreArraysNotNull(t *testing.T) {
	s := sampleSummary()
	s.Authors = nil
	s.TopFiles = nil
	s.ExtensionDistribution = nil
	s.RecentCommits = nil
	s.Timeline = models.ActivityTimeline{}
	s.Repo.Changes = nil

	out := renderWithOptions(t, RenderJSON, s, RenderOptions{Format: FormatJSON})
	if strings.Contains(out, "null") {
		t.Errorf("JSON must serialize empty slices as [] not null:\n%s", out)
	}
	var doc struct {
		Summary struct {
			Authors               []any `json:"authors"`
			TopFiles              []any `json:"top_files"`
			ExtensionDistribution []any `json:"extension_distribution"`
			RecentCommits         []any `json:"recent_commits"`
			Timeline              struct {
				Buckets []any `json:"buckets"`
				ByHour  []any `json:"by_hour"`
				ByDay   []any `json:"by_day_of_week"`
			} `json:"timeline"`
			Repo struct {
				Changes []any `json:"changes"`
			} `json:"repo"`
		} `json:"summary"`
		Filters struct {
			Since    string `json:"since"`
			Until    string `json:"until"`
			Last     string `json:"last"`
			Author   string `json:"author"`
			Path     string `json:"path"`
			NoMerges bool   `json:"no_merges"`
			NumStat  bool   `json:"numstat"`
		} `json:"filters"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, out)
	}
	if doc.Summary.Authors == nil || doc.Summary.TopFiles == nil ||
		doc.Summary.ExtensionDistribution == nil || doc.Summary.RecentCommits == nil {
		t.Errorf("summary slices must be [] (non-nil) in JSON:\n%s", out)
	}
	if doc.Summary.Timeline.Buckets == nil || doc.Summary.Timeline.ByHour == nil || doc.Summary.Timeline.ByDay == nil {
		t.Errorf("timeline slices must be [] (non-nil) in JSON:\n%s", out)
	}
	if doc.Summary.Repo.Changes == nil {
		t.Errorf("summary.repo.changes must be [] (non-nil) in JSON:\n%s", out)
	}
}

func TestMarkdownEnhancedSectionsAndDisclaimer(t *testing.T) {
	s := sampleSummary()
	s.Authors[0].Name = "Alice | Admin"
	s.ExtensionDistribution[0].Extension = ".g|o"
	s.RecentCommits[0].Subject = "pesan | pipa\nbaris dua"
	s.LastInput = "7d"

	out := renderWithOptions(t, MarkdownWithOptions, s, RenderOptions{Format: FormatMarkdown, Color: ColorAlways, UseColor: true})
	if strings.Contains(out, "\x1b") {
		t.Error("markdown output must not contain ANSI")
	}
	for _, want := range []string{
		"| Total commit | 12 |",
		"| Jumlah author (Top-N) | 2 |",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("markdown missing KPI %q\n%s", want, out)
		}
	}
	// Baris KPI line stats hadir bila NumStat.
	for _, want := range []string{"+18", "-4", "Baris ditambahkan", "Baris dihapus"} {
		if !strings.Contains(out, want) {
			t.Errorf("markdown missing numstat KPI detail %q\n%s", want, out)
		}
	}
	// Tabel ekstensi (pipa pada ekstensi ter-escape).
	if !strings.Contains(out, "Distribusi Ekstensi") {
		t.Errorf("markdown missing extension section:\n%s", out)
	}
	if !strings.Contains(out, `.g\|o`) {
		t.Errorf("markdown should escape pipe in extension cell:\n%s", out)
	}
	// Timeline ASCII (grafik memakai karakter ASCII, bukan blok Unicode).
	for _, want := range []string{"Timeline Aktivitas", "daily", "2026-12-10", "2026-12-20", "####", "...."} {
		if !strings.Contains(out, want) {
			t.Errorf("markdown missing timeline element %q\n%s", want, out)
		}
	}
	// RecentCommits dengan short hash, merge marker, escaping pipa.
	for _, want := range []string{"Commit Terbaru", "0123456", "fedcba9", "[merge]", `pesan \| pipa\nbaris dua`} {
		if !strings.Contains(out, want) {
			t.Errorf("markdown missing recent commit element %q\n%s", want, out)
		}
	}
	// Disclaimer dan kebijakan.
	for _, want := range []string{"bukan ukuran kualitas kode", "merge commit dihitung"} {
		if !strings.Contains(out, want) {
			t.Errorf("markdown missing disclaimer/policy %q", want)
		}
	}
	if strings.Contains(out, "BR-GV-") || strings.Contains(out, "MVP") {
		t.Errorf("markdown should not expose internal rule codes or MVP wording:\n%s", out)
	}
	// Escaping pipa pada author.
	if !strings.Contains(out, `Alice \| Admin`) {
		t.Errorf("markdown should escape pipe in author table:\n%s", out)
	}
}

func TestUnbornEmptyRepoAcrossFormats(t *testing.T) {
	wib := time.FixedZone("WIB", 7*60*60)
	s := models.ActivitySummary{
		Repo: models.RepoInfo{
			Path:   `D:\Projects\empty`,
			Branch: "main",
			Unborn: true,
		},
		GeneratedAt: time.Date(2026, 12, 28, 10, 15, 0, 0, wib),
	}

	for name, out := range map[string]string{
		"summary-table":  renderWithOptions(t, SummaryWithOptions, s, RenderOptions{Format: FormatTable}),
		"activity-table": renderWithOptions(t, ActivityWithOptions, s, RenderOptions{Format: FormatTable}),
		"json":           renderWithOptions(t, RenderJSON, s, RenderOptions{Format: FormatJSON}),
		"markdown":       renderWithOptions(t, MarkdownWithOptions, s, RenderOptions{Format: FormatMarkdown}),
	} {
		if out == "" {
			t.Errorf("%s output empty for unborn repo", name)
		}
		if strings.Contains(out, "\x1b") {
			t.Errorf("%s output contains ANSI for unborn repo", name)
		}
	}

	jsonOut := renderWithOptions(t, RenderJSON, s, RenderOptions{Format: FormatJSON})
	var doc struct {
		SchemaVersion string `json:"schema_version"`
		Summary       struct {
			TotalCommits          int   `json:"total_commits"`
			Authors               []any `json:"authors"`
			TopFiles              []any `json:"top_files"`
			ExtensionDistribution []any `json:"extension_distribution"`
			RecentCommits         []any `json:"recent_commits"`
		} `json:"summary"`
	}
	if err := json.Unmarshal([]byte(jsonOut), &doc); err != nil {
		t.Fatalf("unborn JSON invalid: %v\n%s", err, jsonOut)
	}
	if doc.SchemaVersion != "1.0" {
		t.Errorf("unborn schema_version = %q", doc.SchemaVersion)
	}
	if doc.Summary.TotalCommits != 0 {
		t.Errorf("unborn total_commits = %d", doc.Summary.TotalCommits)
	}
	if doc.Summary.Authors == nil || doc.Summary.TopFiles == nil ||
		doc.Summary.ExtensionDistribution == nil || doc.Summary.RecentCommits == nil {
		t.Errorf("unborn JSON slices must be [] not null:\n%s", jsonOut)
	}

	summaryOut := renderWithOptions(t, SummaryWithOptions, s, RenderOptions{Format: FormatTable})
	if !strings.Contains(summaryOut, "[INFO]") || !strings.Contains(summaryOut, "unborn") {
		t.Errorf("unborn summary should use [INFO] and mention unborn:\n%s", summaryOut)
	}
}

func TestActivityIncludesExtensionsTimelineAndRecentCommits(t *testing.T) {
	s := sampleSummary()
	s.RecentCommits = make([]models.CommitSummary, 0, 12)
	wib := time.FixedZone("WIB", 7*60*60)
	for i := 0; i < 12; i++ {
		s.RecentCommits = append(s.RecentCommits, models.CommitSummary{
			Hash:         fmt.Sprintf("hash-%02d-full", i),
			ShortHash:    fmt.Sprintf("c%06d", i),
			Author:       "Alice",
			Email:        "alice@example.com",
			Date:         time.Date(2026, 12, 20-i, 9, 0, 0, 0, wib),
			Subject:      fmt.Sprintf("subjek-%02d", i),
			LinesAdded:   1,
			LinesDeleted: 1,
		})
	}

	out := renderWithOptions(t, ActivityWithOptions, s, RenderOptions{Format: FormatTable})
	for _, want := range []string{
		"Distribusi ekstensi",
		".go",
		"(no ext)",
		".gitignore",
		"Timeline",
		"daily",
		"2026-12-10",
		"2026-12-20",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("activity table missing %q\n%s", want, out)
		}
	}
	// Recent commits terbatas maks 10.
	for _, want := range []string{"subjek-00", "subjek-09"} {
		if !strings.Contains(out, want) {
			t.Errorf("activity should include recent commit %q:\n%s", want, out)
		}
	}
	for _, unwanted := range []string{"subjek-10", "subjek-11"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("activity should cap recent commits at 10 entries, found %q:\n%s", unwanted, out)
		}
	}
	// NumStat lines present.
	for _, want := range []string{"+1/-1", "+18", "-4"} {
		if !strings.Contains(out, want) {
			t.Errorf("activity table missing numstat detail %q\n%s", want, out)
		}
	}
	// Bar chart glyphs terjaga pada mode default (bukan plain/ascii).
	if !containsAny(out, "█", "▓", "░") {
		t.Errorf("activity default table should include unicode bar chart glyphs:\n%s", out)
	}
}

func TestActivityTruncatesLongPathKeepingExtension(t *testing.T) {
	s := sampleSummary()
	longPath := "src/very/deep/nested/directory/structure/with/many/segments/controller/handler_test.go"
	s.TopFiles = []models.FileChangeFrequency{{Path: longPath, ChangeCount: 3}}

	out := renderWithOptions(t, ActivityWithOptions, s, RenderOptions{Format: FormatTable})
	if strings.Contains(out, longPath) {
		t.Errorf("activity should truncate long path:\n%s", out)
	}
	if !strings.Contains(out, "…") || !strings.Contains(out, "handler_test.go") {
		t.Errorf("activity truncated path should keep ellipsis and extension:\n%s", out)
	}
}

func TestSummaryHasFollowUpHintAndDisclaimer(t *testing.T) {
	s := sampleSummary()
	out := renderWithOptions(t, SummaryWithOptions, s, RenderOptions{Format: FormatTable})
	if !strings.Contains(out, "activity") {
		t.Errorf("summary should include follow-up hint mentioning activity:\n%s", out)
	}
	if strings.Contains(out, "BR-GV-") || strings.Contains(out, "MVP") {
		t.Errorf("summary should not expose internal rule codes or MVP wording:\n%s", out)
	}
	// Pastikan hanya/relevan satu baris hint di bawah summary.
	if !strings.Contains(out, "gitveyra") {
		t.Errorf("summary hint should mention a gitveyra command:\n%s", out)
	}
}
