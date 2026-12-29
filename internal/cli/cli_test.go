package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
)

func runCLI(args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = RunContext(context.Background(), args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func assertNoANSI(t *testing.T, label, value string) {
	t.Helper()
	if strings.Contains(value, "\x1b") {
		t.Errorf("%s contains raw ANSI escape: %q", label, value)
	}
}

func fixtureEnv(extra ...string) []string {
	base := os.Environ()
	env := make([]string, 0, len(base)+2+len(extra))
	for _, entry := range base {
		name, _, ok := strings.Cut(entry, "=")
		if ok && strings.HasPrefix(strings.ToUpper(name), "GIT_") {
			continue
		}
		env = append(env, entry)
	}
	env = append(env, "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")
	env = append(env, extra...)
	return env
}

func runFixtureGit(t *testing.T, dir string, extraEnv []string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = fixtureEnv(extraEnv...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v gagal: %v\n%s", args, err, out)
	}
	return string(out)
}

func initFixtureRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runFixtureGit(t, dir, nil, "init", "--quiet", "--initial-branch=main", ".")
	runFixtureGit(t, dir, nil, "config", "user.name", "Fixture User")
	runFixtureGit(t, dir, nil, "config", "user.email", "fixture@example.com")
	runFixtureGit(t, dir, nil, "config", "commit.gpgsign", "false")
	runFixtureGit(t, dir, nil, "config", "core.autocrlf", "false")
	return dir
}

func commitFixtureFile(t *testing.T, dir, rel, content, message, author, email, date string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll(%q) error = %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile(%q) error = %v", path, err)
	}
	env := []string{
		"GIT_AUTHOR_NAME=" + author,
		"GIT_AUTHOR_EMAIL=" + email,
		"GIT_COMMITTER_NAME=" + author,
		"GIT_COMMITTER_EMAIL=" + email,
		"GIT_AUTHOR_DATE=" + date,
		"GIT_COMMITTER_DATE=" + date,
	}
	runFixtureGit(t, dir, env, "add", "-A")
	runFixtureGit(t, dir, env, "commit", "--quiet", "--no-verify", "-m", message)
}

func createFixtureRepo(t *testing.T) string {
	t.Helper()
	dir := initFixtureRepo(t)
	commitFixtureFile(t, dir, "a.txt", "baris satu\n", "first commit", "Alice Dev", "alice@example.com", "2026-12-10T10:00:00+07:00")
	commitFixtureFile(t, dir, "a.txt", "baris satu\nbaris dua\n", "update a", "Alice Dev", "alice@example.com", "2026-12-10T11:00:00+07:00")
	commitFixtureFile(t, dir, "docs/b.md", "dokumen\n", "add docs", "Bob Ops", "bob@example.com", "2026-12-11T09:00:00+07:00")
	return dir
}

type repoSnapshot struct {
	Status string
	Head   string
	Files  []string
}

func snapshotRepo(t *testing.T, repo string) repoSnapshot {
	t.Helper()
	status := runFixtureGit(t, repo, nil, "status", "--porcelain")
	head := strings.TrimSpace(runFixtureGit(t, repo, nil, "rev-parse", "HEAD"))
	var files []string
	err := filepath.WalkDir(repo, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(repo, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if rel == ".git" || strings.HasPrefix(rel, ".git"+string(os.PathSeparator)) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.IsDir() {
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("WalkDir(%q) error = %v", repo, err)
	}
	sort.Strings(files)
	return repoSnapshot{Status: status, Head: head, Files: files}
}

func TestRunHelp(t *testing.T) {
	if code := Run([]string{"help"}); code != 0 {
		t.Fatalf("expected exit code 0, got %d", code)
	}
}

func TestRunUnknownCommand(t *testing.T) {
	if code := Run([]string{"unknown"}); code != 1 {
		t.Fatalf("expected exit code 1, got %d", code)
	}
}

func TestHelpVariants(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"no args", nil, "Penggunaan:"},
		{"help", []string{"help"}, "Penggunaan:"},
		{"-h", []string{"-h"}, "Penggunaan:"},
		{"--help", []string{"--help"}, "Penggunaan:"},
		{"summary --help", []string{"summary", "--help"}, "gitveyra summary"},
		{"activity --help", []string{"activity", "--help"}, "gitveyra activity"},
		{"report --help", []string{"report", "--help"}, "--output"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out, errOut := runCLI(tt.args...)
			if code != 0 {
				t.Fatalf("exit code = %d, want 0; stderr = %q", code, errOut)
			}
			if errOut != "" {
				t.Errorf("stderr = %q, want empty", errOut)
			}
			if !strings.Contains(out, tt.want) {
				t.Errorf("stdout missing %q\nstdout:\n%s", tt.want, out)
			}
			if tt.name != "no args" && !strings.Contains(out, "Contoh:") {
				t.Errorf("help should include usage examples\nstdout:\n%s", out)
			}
			assertNoANSI(t, "help stdout", out)
		})
	}
}

func TestEndToEndSummaryActivityReport(t *testing.T) {
	repo := createFixtureRepo(t)
	before := snapshotRepo(t, repo)

	code, summaryOut, errOut := runCLI("summary", "--repo", repo, "--since", "2026-12-01", "--until", "2026-12-31", "--top", "5")
	if code != 0 {
		t.Fatalf("summary exit code = %d, want 0; stderr = %q", code, errOut)
	}
	if errOut != "" {
		t.Errorf("summary stderr = %q, want empty", errOut)
	}
	for _, want := range []string{"Ringkasan Repository GitVeyra", "Total commit  : 3", "a.txt (2 perubahan)", "docs/b.md (1 perubahan)", "clean"} {
		if !strings.Contains(summaryOut, want) {
			t.Errorf("summary stdout missing %q\nstdout:\n%s", want, summaryOut)
		}
	}
	assertNoANSI(t, "summary stdout", summaryOut)

	code, activityOut, errOut := runCLI("activity", "--repo", repo, "--since", "2026-12-01", "--until", "2026-12-31", "--top", "5")
	if code != 0 {
		t.Fatalf("activity exit code = %d, want 0; stderr = %q", code, errOut)
	}
	if errOut != "" {
		t.Errorf("activity stderr = %q, want empty", errOut)
	}
	for _, want := range []string{
		"Aktivitas Repository GitVeyra",
		"Total commit  : 3",
		"Alice Dev <alice@example.com> - 2 commit",
		"Bob Ops <bob@example.com> - 1 commit",
		"a.txt - 2 perubahan",
		"docs/b.md - 1 perubahan",
	} {
		if !strings.Contains(activityOut, want) {
			t.Errorf("activity stdout missing %q\nstdout:\n%s", want, activityOut)
		}
	}
	assertNoANSI(t, "activity stdout", activityOut)

	outDir := t.TempDir()
	reportPath := filepath.Join(outDir, "report.md")
	code, reportOut, errOut := runCLI("report", "--repo", repo, "--since", "2026-12-01", "--until", "2026-12-31", "--top", "5", "--output", reportPath)
	if code != 0 {
		t.Fatalf("report exit code = %d, want 0; stderr = %q", code, errOut)
	}
	if errOut != "" {
		t.Errorf("report stderr = %q, want empty", errOut)
	}
	if !strings.Contains(reportOut, "[OK]") || !strings.Contains(reportOut, filepath.Clean(reportPath)) {
		t.Errorf("report stdout should confirm written path, got:\n%s", reportOut)
	}
	assertNoANSI(t, "report stdout", reportOut)

	reportData, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatalf("ReadFile(%q) error = %v", reportPath, err)
	}
	reportText := string(reportData)
	for _, want := range []string{
		"# Laporan Aktivitas Repository GitVeyra",
		"| Total commit | 3 |",
		"| Alice Dev | alice@example.com | 2 |",
		"| 1 | a.txt | 2 |",
	} {
		if !strings.Contains(reportText, want) {
			t.Errorf("report content missing %q\ncontent:\n%s", want, reportText)
		}
	}

	after := snapshotRepo(t, repo)
	if !reflect.DeepEqual(before, after) {
		t.Errorf("repository fixture changed during read-only commands\nbefore: %+v\nafter:  %+v", before, after)
	}
}

func TestReportDefaultOutputInsideRepoRejected(t *testing.T) {
	repo := createFixtureRepo(t)
	before := snapshotRepo(t, repo)
	t.Chdir(repo)

	code, out, errOut := runCLI("report", "--repo", repo)
	if code != 3 {
		t.Fatalf("exit code = %d, want 3; stdout = %q; stderr = %q", code, out, errOut)
	}
	if out != "" {
		t.Errorf("stdout = %q, want empty on error", out)
	}
	if !strings.Contains(errOut, "[ERROR]") {
		t.Errorf("stderr should start with [ERROR], got %q", errOut)
	}
	if !strings.Contains(errOut, "di dalam repository target") {
		t.Errorf("stderr should explain output is inside target repo, got %q", errOut)
	}
	assertNoANSI(t, "stderr", errOut)

	if _, err := os.Stat(filepath.Join(repo, "gitveyra-report.md")); !os.IsNotExist(err) {
		t.Errorf("default report inside repo must not be created, stat err = %v", err)
	}
	after := snapshotRepo(t, repo)
	if !reflect.DeepEqual(before, after) {
		t.Errorf("repository fixture changed after rejected report\nbefore: %+v\nafter:  %+v", before, after)
	}
}

func TestReportOutsideRepoOverwritePolicy(t *testing.T) {
	repo := createFixtureRepo(t)
	outDir := t.TempDir()
	target := filepath.Join(outDir, "laporan.md")

	code, _, errOut := runCLI("report", "--repo", repo, "--output", target)
	if code != 0 {
		t.Fatalf("first report exit code = %d, want 0; stderr = %q", code, errOut)
	}
	first, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("ReadFile(%q) error = %v", target, err)
	}

	code, _, errOut = runCLI("report", "--repo", repo, "--output", target)
	if code != 3 {
		t.Fatalf("second report without --force exit code = %d, want 3; stderr = %q", code, errOut)
	}
	if !strings.Contains(errOut, "[ERROR]") || !strings.Contains(errOut, "--force") {
		t.Errorf("stderr should mention [ERROR] and --force, got %q", errOut)
	}
	if !strings.Contains(errOut, "sudah ada") && !strings.Contains(errOut, "exists") {
		t.Errorf("stderr should explain existing file, got %q", errOut)
	}
	unchanged, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("ReadFile(%q) error = %v", target, err)
	}
	if string(unchanged) != string(first) {
		t.Errorf("existing report changed without --force")
	}

	sentinel := []byte("isi lama yang harus diganti dengan --force\n")
	if err := os.WriteFile(target, sentinel, 0o644); err != nil {
		t.Fatalf("WriteFile(%q) error = %v", target, err)
	}
	code, out, errOut := runCLI("report", "--repo", repo, "--output", target, "--force")
	if code != 0 {
		t.Fatalf("report --force exit code = %d, want 0; stderr = %q", code, errOut)
	}
	if !strings.Contains(out, "[OK]") {
		t.Errorf("report --force stdout missing [OK]: %q", out)
	}
	forced, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("ReadFile(%q) error = %v", target, err)
	}
	if string(forced) == string(sentinel) || !strings.Contains(string(forced), "# Laporan Aktivitas Repository GitVeyra") {
		t.Errorf("--force did not replace existing file with full report")
	}
}

func TestReportWriterErrorsExit3(t *testing.T) {
	repo := createFixtureRepo(t)
	outDir := t.TempDir()
	targetDir := filepath.Join(outDir, "sudah-direktori")
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		t.Fatal(err)
	}
	missingParentTarget := filepath.Join(outDir, "induk-tidak-ada", "report.md")

	for name, target := range map[string]string{
		"directory target":   targetDir,
		"missing parent dir": missingParentTarget,
		"contains repo path": filepath.Join(repo, "report.md"),
	} {
		t.Run(name, func(t *testing.T) {
			code, out, errOut := runCLI("report", "--repo", repo, "--output", target, "--force")
			if code != 3 {
				t.Fatalf("exit code = %d, want 3; stdout = %q; stderr = %q", code, out, errOut)
			}
			if !strings.Contains(errOut, "[ERROR]") {
				t.Errorf("stderr should start with [ERROR], got %q", errOut)
			}
		})
	}
}

func TestEmptyUnbornRepositoryAndFilterNoResults(t *testing.T) {
	emptyRepo := initFixtureRepo(t)

	code, out, errOut := runCLI("summary", "--repo", emptyRepo)
	if code != 0 {
		t.Fatalf("empty summary exit code = %d, want 0; stderr = %q", code, errOut)
	}
	if !strings.Contains(out, "unborn") || !strings.Contains(out, "belum memiliki commit") {
		t.Errorf("empty summary should explain unborn HEAD\nstdout:\n%s", out)
	}

	code, out, errOut = runCLI("activity", "--repo", emptyRepo)
	if code != 0 {
		t.Fatalf("empty activity exit code = %d, want 0; stderr = %q", code, errOut)
	}
	if !strings.Contains(out, "unborn") {
		t.Errorf("empty activity should explain unborn HEAD\nstdout:\n%s", out)
	}

	reportPath := filepath.Join(t.TempDir(), "empty-report.md")
	code, _, errOut = runCLI("report", "--repo", emptyRepo, "--output", reportPath)
	if code != 0 {
		t.Fatalf("empty report exit code = %d, want 0; stderr = %q", code, errOut)
	}
	reportData, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatalf("ReadFile(%q) error = %v", reportPath, err)
	}
	if !strings.Contains(string(reportData), "unborn") {
		t.Errorf("empty report should mention unborn HEAD\ncontent:\n%s", reportData)
	}

	repo := createFixtureRepo(t)
	code, out, errOut = runCLI("summary", "--repo", repo, "--since", "2020-01-01", "--until", "2020-01-02")
	if code != 0 {
		t.Fatalf("filter no results exit code = %d, want 0; stderr = %q", code, errOut)
	}
	if !strings.Contains(out, "Tidak ada commit dalam rentang filter") {
		t.Errorf("filter no results should be informative\nstdout:\n%s", out)
	}
}

func TestUsageValidationErrorsExit1(t *testing.T) {
	repo := createFixtureRepo(t)
	tests := []struct {
		name string
		args []string
	}{
		{"invalid since", []string{"summary", "--repo", repo, "--since", "not-a-date"}},
		{"invalid until", []string{"activity", "--repo", repo, "--until", "2026-13-01"}},
		{"since equal until", []string{"summary", "--repo", repo, "--since", "2026-12-10T00:00:00Z", "--until", "2026-12-10T00:00:00Z"}},
		{"since after until", []string{"summary", "--repo", repo, "--since", "2026-12-11", "--until", "2026-12-10"}},
		{"top zero", []string{"summary", "--repo", repo, "--top", "0"}},
		{"top negative", []string{"activity", "--repo", repo, "--top", "-1"}},
		{"top 101", []string{"report", "--repo", repo, "--top", "101"}},
		{"top not number", []string{"summary", "--repo", repo, "--top", "abc"}},
		{"unknown flag", []string{"report", "--repo", repo, "--unknown-flag"}},
		{"unknown summary flag", []string{"summary", "--repo", repo, "--force"}},
		{"extra positional arg", []string{"summary", "--repo", repo, "extra"}},
		{"empty output", []string{"report", "--repo", repo, "--output", ""}},
		{"unknown command", []string{"tidak-ada"}},
		{"missing flag value", []string{"summary", "--repo"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out, errOut := runCLI(tt.args...)
			if code != 1 {
				t.Fatalf("exit code = %d, want 1; stdout = %q; stderr = %q", code, out, errOut)
			}
			if !strings.Contains(errOut, "[ERROR]") {
				t.Errorf("stderr should contain [ERROR], got %q", errOut)
			}
			if out != "" {
				t.Errorf("stdout = %q, want empty on usage error", out)
			}
			assertNoANSI(t, "stderr", errOut)
		})
	}
}

func TestVersionCommand(t *testing.T) {
	t.Run("default version exits 0 and prints version", func(t *testing.T) {
		code, out, errOut := runCLI("version")
		if code != 0 {
			t.Fatalf("exit code = %d, want 0; stderr = %q", code, errOut)
		}
		if errOut != "" {
			t.Errorf("stderr = %q, want empty", errOut)
		}
		if !strings.Contains(out, Version) || !strings.Contains(out, "1.1.0") {
			t.Errorf("version stdout should contain version %q, got %q", Version, out)
		}
		if strings.Count(strings.TrimSpace(out), "\n") != 0 {
			t.Errorf("version stdout should be one concise line, got %q", out)
		}
		assertNoANSI(t, "version stdout", out)
	})

	t.Run("Version and Commit overrides are reflected", func(t *testing.T) {
		oldVersion, oldCommit := Version, Commit
		t.Cleanup(func() {
			Version, Commit = oldVersion, oldCommit
		})
		Version = "9.9.9"
		Commit = "abc1234"

		code, out, errOut := runCLI("version")
		if code != 0 {
			t.Fatalf("exit code = %d, want 0; stderr = %q", code, errOut)
		}
		if !strings.Contains(out, "9.9.9") || !strings.Contains(out, "abc1234") {
			t.Errorf("version stdout = %q, want overridden version and commit", out)
		}
		assertNoANSI(t, "version stdout", out)
	})

	t.Run("version help exits 0", func(t *testing.T) {
		code, out, errOut := runCLI("version", "--help")
		if code != 0 {
			t.Fatalf("exit code = %d, want 0; stderr = %q", code, errOut)
		}
		if errOut != "" {
			t.Errorf("stderr = %q, want empty", errOut)
		}
		for _, want := range []string{"gitveyra version", "Penggunaan:", "Contoh:"} {
			if !strings.Contains(out, want) {
				t.Errorf("version --help missing %q\nstdout:\n%s", want, out)
			}
		}
		assertNoANSI(t, "version help stdout", out)
	})

	rejected := []struct {
		name string
		args []string
	}{
		{"extra positional arg", []string{"version", "extra"}},
		{"multiple extra positional args", []string{"version", "extra", "lagi"}},
		{"unknown flag", []string{"version", "--unknown-flag"}},
		{"unknown short flag", []string{"version", "-x"}},
		{"help with extra positional arg", []string{"version", "--help", "extra"}},
	}
	for _, tt := range rejected {
		t.Run(tt.name, func(t *testing.T) {
			code, out, errOut := runCLI(tt.args...)
			if code != 1 {
				t.Fatalf("exit code = %d, want 1; stdout = %q; stderr = %q", code, out, errOut)
			}
			if out != "" {
				t.Errorf("stdout = %q, want empty on usage error", out)
			}
			if !strings.Contains(errOut, "[ERROR]") {
				t.Errorf("stderr should contain [ERROR], got %q", errOut)
			}
			assertNoANSI(t, "stderr", errOut)
		})
	}
}

type cliJSONDoc struct {
	SchemaVersion string `json:"schema_version"`
	Version       string `json:"version"`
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
		TotalCommits int `json:"total_commits"`
		LinesAdded   int `json:"lines_added"`
		LinesDeleted int `json:"lines_deleted"`
		Authors      []struct {
			Name        string `json:"name"`
			Email       string `json:"email"`
			CommitCount int    `json:"commit_count"`
		} `json:"authors"`
		TopFiles []struct {
			Path        string `json:"path"`
			ChangeCount int    `json:"change_count"`
		} `json:"top_files"`
		RecentCommits []struct {
			Subject string `json:"subject"`
			IsMerge bool   `json:"is_merge"`
		} `json:"recent_commits"`
	} `json:"summary"`
}

func decodeJSONOutput(t *testing.T, out string) cliJSONDoc {
	t.Helper()
	assertNoANSI(t, "json stdout", out)
	var doc cliJSONDoc
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("stdout is not valid JSON: %v\nstdout:\n%s", err, out)
	}
	if doc.SchemaVersion != "1.0" {
		t.Errorf("schema_version = %q, want %q", doc.SchemaVersion, "1.0")
	}
	if doc.Version == "" {
		t.Errorf("version field is empty in JSON output")
	}
	return doc
}

func createRecentFixtureRepo(t *testing.T) string {
	t.Helper()
	dir := initFixtureRepo(t)
	now := time.Now()
	commitFixtureFile(t, dir, "src/a.txt", "satu\n", "recent alice", "Alice Dev", "alice@example.com", now.Add(-48*time.Hour).Format(time.RFC3339))
	commitFixtureFile(t, dir, "docs/b.md", "dua\n", "recent bob", "Bob Ops", "bob@example.com", now.Add(-3*time.Hour).Format(time.RFC3339))
	commitFixtureFile(t, dir, "old.txt", "tiga\n", "old alice", "Alice Dev", "alice@example.com", now.Add(-30*24*time.Hour).Format(time.RFC3339))
	return dir
}

func createMergeFixtureRepo(t *testing.T) string {
	t.Helper()
	dir := initFixtureRepo(t)
	commitFixtureFile(t, dir, "base.txt", "base\n", "base commit", "Alice Dev", "alice@example.com", "2026-12-10T10:00:00+07:00")
	runFixtureGit(t, dir, nil, "checkout", "--quiet", "-b", "feature")
	commitFixtureFile(t, dir, "feature.txt", "feature\n", "feature commit", "Bob Ops", "bob@example.com", "2026-12-10T11:00:00+07:00")
	runFixtureGit(t, dir, nil, "checkout", "--quiet", "main")
	commitFixtureFile(t, dir, "main.txt", "main\n", "main commit", "Alice Dev", "alice@example.com", "2026-12-10T12:00:00+07:00")
	env := []string{
		"GIT_AUTHOR_NAME=Alice Dev",
		"GIT_AUTHOR_EMAIL=alice@example.com",
		"GIT_COMMITTER_NAME=Alice Dev",
		"GIT_COMMITTER_EMAIL=alice@example.com",
		"GIT_AUTHOR_DATE=2026-12-10T13:00:00+07:00",
		"GIT_COMMITTER_DATE=2026-12-10T13:00:00+07:00",
	}
	runFixtureGit(t, dir, env, "merge", "--no-ff", "-m", "merge feature", "feature")
	return dir
}

func TestEndToEndV11FormatsAndColor(t *testing.T) {
	repo := createFixtureRepo(t)
	before := snapshotRepo(t, repo)

	for _, sub := range []string{"summary", "activity"} {
		t.Run(sub+" format json valid and no ANSI even color always", func(t *testing.T) {
			code, out, errOut := runCLI(sub, "--repo", repo, "--format", "json", "--color", "always")
			if code != 0 {
				t.Fatalf("exit code = %d, want 0; stderr = %q", code, errOut)
			}
			if errOut != "" {
				t.Errorf("stderr = %q, want empty", errOut)
			}
			doc := decodeJSONOutput(t, out)
			if doc.Summary.TotalCommits != 3 {
				t.Errorf("summary.total_commits = %d, want 3", doc.Summary.TotalCommits)
			}
		})

		t.Run(sub+" format markdown exits 0 and no ANSI", func(t *testing.T) {
			code, out, errOut := runCLI(sub, "--repo", repo, "--format", "markdown", "--color", "always")
			if code != 0 {
				t.Fatalf("exit code = %d, want 0; stderr = %q", code, errOut)
			}
			if errOut != "" {
				t.Errorf("stderr = %q, want empty", errOut)
			}
			assertNoANSI(t, sub+" markdown stdout", out)
			for _, want := range []string{"# Laporan Aktivitas Repository GitVeyra", "| Total commit | 3 |"} {
				if !strings.Contains(out, want) {
					t.Errorf("%s markdown stdout missing %q\nstdout:\n%s", sub, want, out)
				}
			}
		})
	}

	t.Run("color always on table emits ANSI", func(t *testing.T) {
		code, out, errOut := runCLI("summary", "--repo", repo, "--color", "always")
		if code != 0 {
			t.Fatalf("exit code = %d, want 0; stderr = %q", code, errOut)
		}
		if !strings.Contains(out, "\x1b[") {
			t.Errorf("summary --color always should emit ANSI on table format\nstdout:\n%s", out)
		}
	})

	t.Run("plain suppresses color despite color always and forces ascii", func(t *testing.T) {
		code, out, errOut := runCLI("summary", "--repo", repo, "--color", "always", "--plain")
		if code != 0 {
			t.Fatalf("exit code = %d, want 0; stderr = %q", code, errOut)
		}
		assertNoANSI(t, "summary --plain --color always stdout", out)
		if strings.Contains(out, "─") {
			t.Errorf("--plain output should not contain Unicode rule characters\nstdout:\n%s", out)
		}
		if !strings.Contains(out, "Ringkasan Repository GitVeyra") {
			t.Errorf("summary --plain missing title\nstdout:\n%s", out)
		}
	})

	t.Run("ascii output has no ANSI and no Unicode symbols", func(t *testing.T) {
		code, out, errOut := runCLI("summary", "--repo", repo, "--ascii")
		if code != 0 {
			t.Fatalf("summary --ascii exit code = %d, want 0; stderr = %q", code, errOut)
		}
		assertNoANSI(t, "summary --ascii stdout", out)
		for _, banned := range []string{"─", "…", "█", "░"} {
			if strings.Contains(out, banned) {
				t.Errorf("summary --ascii contains Unicode symbol %q\nstdout:\n%s", banned, out)
			}
		}

		code, out, errOut = runCLI("activity", "--repo", repo, "--ascii")
		if code != 0 {
			t.Fatalf("activity --ascii exit code = %d, want 0; stderr = %q", code, errOut)
		}
		assertNoANSI(t, "activity --ascii stdout", out)
		for _, banned := range []string{"─", "…", "█", "░"} {
			if strings.Contains(out, banned) {
				t.Errorf("activity --ascii contains Unicode symbol %q\nstdout:\n%s", banned, out)
			}
		}
	})

	after := snapshotRepo(t, repo)
	if !reflect.DeepEqual(before, after) {
		t.Errorf("repository fixture changed during new flag commands\nbefore: %+v\nafter:  %+v", before, after)
	}
}

func TestLastFilterBehavior(t *testing.T) {
	repo := createRecentFixtureRepo(t)

	for _, sub := range []string{"summary", "activity"} {
		t.Run(sub+" --last 7d succeeds and filters old commit", func(t *testing.T) {
			code, out, errOut := runCLI(sub, "--repo", repo, "--format", "json", "--last", "7d")
			if code != 0 {
				t.Fatalf("exit code = %d, want 0; stderr = %q", code, errOut)
			}
			if errOut != "" {
				t.Errorf("stderr = %q, want empty", errOut)
			}
			doc := decodeJSONOutput(t, out)
			if doc.Summary.TotalCommits != 2 {
				t.Errorf("summary.total_commits = %d, want 2", doc.Summary.TotalCommits)
			}
			if doc.Filters.Last != "7d" {
				t.Errorf("filters.last = %q, want %q", doc.Filters.Last, "7d")
			}
			if doc.Filters.Since != "" || doc.Filters.Until != "" {
				t.Errorf("filters since/until = %q/%q, want empty", doc.Filters.Since, doc.Filters.Until)
			}
		})
	}

	invalid := []struct {
		name string
		args []string
	}{
		{"last zero", []string{"summary", "--repo", repo, "--last", "0d"}},
		{"last invalid unit", []string{"activity", "--repo", repo, "--last", "7w"}},
		{"last non numeric", []string{"summary", "--repo", repo, "--last", "abc"}},
		{"last with since", []string{"summary", "--repo", repo, "--last", "7d", "--since", "2026-01-01"}},
		{"last with until", []string{"activity", "--repo", repo, "--last", "7d", "--until", "2026-12-31"}},
		{"last with since and until", []string{"report", "--repo", repo, "--last", "7d", "--since", "2026-01-01", "--until", "2026-12-31", "--output", filepath.Join(t.TempDir(), "r.md")}},
	}
	for _, tt := range invalid {
		t.Run(tt.name, func(t *testing.T) {
			code, out, errOut := runCLI(tt.args...)
			if code != 1 {
				t.Fatalf("exit code = %d, want 1; stdout = %q; stderr = %q", code, out, errOut)
			}
			if out != "" {
				t.Errorf("stdout = %q, want empty on usage error", out)
			}
			if !strings.Contains(errOut, "[ERROR]") {
				t.Errorf("stderr should contain [ERROR], got %q", errOut)
			}
			assertNoANSI(t, "stderr", errOut)
		})
	}
}

func TestValidationBeforeGitAccess(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "tidak-ada")
	outTarget := filepath.Join(t.TempDir(), "report.md")
	tests := []struct {
		name string
		args []string
	}{
		{"invalid last", []string{"summary", "--repo", missing, "--last", "0d"}},
		{"last conflicts with since", []string{"activity", "--repo", missing, "--last", "7d", "--since", "2026-01-01"}},
		{"invalid format", []string{"summary", "--repo", missing, "--format", "xml"}},
		{"invalid color", []string{"activity", "--repo", missing, "--color", "rainbow"}},
		{"report unsupported format json", []string{"report", "--repo", missing, "--format", "json", "--output", outTarget}},
		{"report unsupported format table", []string{"report", "--repo", missing, "--format", "table", "--output", outTarget}},
		{"report invalid format", []string{"report", "--repo", missing, "--format", "xml", "--output", outTarget}},
		{"report empty format", []string{"report", "--repo", missing, "--format", "", "--output", outTarget}},
		{"empty color", []string{"summary", "--repo", missing, "--color", ""}},
		{"invalid top", []string{"summary", "--repo", missing, "--top", "0"}},
		{"invalid since", []string{"summary", "--repo", missing, "--since", "bukan-tanggal"}},
		{"whitespace path", []string{"summary", "--repo", missing, "--path", "   "}},
		{"NUL path", []string{"activity", "--repo", missing, "--path", "a\x00b"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out, errOut := runCLI(tt.args...)
			if code != 1 {
				t.Fatalf("exit code = %d, want 1 (usage error before Git); stdout = %q; stderr = %q", code, out, errOut)
			}
			if out != "" {
				t.Errorf("stdout = %q, want empty on usage error", out)
			}
			if !strings.Contains(errOut, "[ERROR]") {
				t.Errorf("stderr should contain [ERROR], got %q", errOut)
			}
			assertNoANSI(t, "stderr", errOut)
		})
	}
	if _, err := os.Stat(outTarget); !os.IsNotExist(err) {
		t.Errorf("report output must not be created on usage error, stat err = %v", err)
	}
}

func TestFilterForwardingAuthorPathNoMergesNumStat(t *testing.T) {
	t.Run("author substring is case-sensitive on name or email", func(t *testing.T) {
		repo := createFixtureRepo(t)
		code, out, errOut := runCLI("summary", "--repo", repo, "--format", "json", "--author", "Alice")
		if code != 0 {
			t.Fatalf("exit code = %d, want 0; stderr = %q", code, errOut)
		}
		doc := decodeJSONOutput(t, out)
		if doc.Filters.Author != "Alice" {
			t.Errorf("filters.author = %q, want %q", doc.Filters.Author, "Alice")
		}
		if doc.Summary.TotalCommits != 2 {
			t.Errorf("summary.total_commits = %d, want 2", doc.Summary.TotalCommits)
		}
		if len(doc.Summary.Authors) != 1 || doc.Summary.Authors[0].Name != "Alice Dev" || doc.Summary.Authors[0].CommitCount != 2 {
			t.Errorf("authors = %+v, want only Alice Dev (2)", doc.Summary.Authors)
		}

		code, out, errOut = runCLI("activity", "--repo", repo, "--format", "json", "--author", "ALICE")
		if code != 0 {
			t.Fatalf("activity exit code = %d, want 0; stderr = %q", code, errOut)
		}
		doc = decodeJSONOutput(t, out)
		if doc.Filters.Author != "ALICE" {
			t.Errorf("filters.author = %q, want %q", doc.Filters.Author, "ALICE")
		}
		if doc.Summary.TotalCommits != 0 || len(doc.Summary.Authors) != 0 || len(doc.Summary.TopFiles) != 0 {
			t.Errorf("case-mismatched author filter should yield empty result, got total=%d authors=%d files=%d",
				doc.Summary.TotalCommits, len(doc.Summary.Authors), len(doc.Summary.TopFiles))
		}

		code, out, errOut = runCLI("summary", "--repo", repo, "--format", "json", "--author", "bob@example.com")
		if code != 0 {
			t.Fatalf("email author exit code = %d, want 0; stderr = %q", code, errOut)
		}
		doc = decodeJSONOutput(t, out)
		if doc.Summary.TotalCommits != 1 || len(doc.Summary.Authors) != 1 || doc.Summary.Authors[0].Name != "Bob Ops" {
			t.Errorf("email substring filter total=%d authors=%+v, want 1 Bob Ops", doc.Summary.TotalCommits, doc.Summary.Authors)
		}
	})

	t.Run("path forwards to gitreader and result", func(t *testing.T) {
		repo := createFixtureRepo(t)
		code, out, errOut := runCLI("summary", "--repo", repo, "--format", "json", "--path", "docs/b.md")
		if code != 0 {
			t.Fatalf("exit code = %d, want 0; stderr = %q", code, errOut)
		}
		doc := decodeJSONOutput(t, out)
		if doc.Filters.Path != "docs/b.md" {
			t.Errorf("filters.path = %q, want %q", doc.Filters.Path, "docs/b.md")
		}
		if doc.Summary.TotalCommits != 1 {
			t.Errorf("summary.total_commits = %d, want 1", doc.Summary.TotalCommits)
		}
		if len(doc.Summary.TopFiles) != 1 || doc.Summary.TopFiles[0].Path != "docs/b.md" {
			t.Errorf("top_files = %+v, want only docs/b.md", doc.Summary.TopFiles)
		}
		if len(doc.Summary.Authors) != 1 || doc.Summary.Authors[0].Name != "Bob Ops" {
			t.Errorf("authors = %+v, want only Bob Ops", doc.Summary.Authors)
		}
		if len(doc.Summary.RecentCommits) != 1 || doc.Summary.RecentCommits[0].Subject != "add docs" {
			t.Errorf("recent_commits = %+v, want only 'add docs'", doc.Summary.RecentCommits)
		}

		code, out, errOut = runCLI("activity", "--repo", repo, "--format", "json", "--path", `docs\b.md`)
		if code != 0 {
			t.Fatalf("activity backslash path exit code = %d, want 0; stderr = %q", code, errOut)
		}
		doc = decodeJSONOutput(t, out)
		if doc.Summary.TotalCommits != 1 {
			t.Errorf("backslash path total_commits = %d, want 1", doc.Summary.TotalCommits)
		}

		code, out, errOut = runCLI("activity", "--repo", repo, "--path", "docs/b.md")
		if code != 0 {
			t.Fatalf("activity table exit code = %d, want 0; stderr = %q", code, errOut)
		}
		for _, want := range []string{"Total commit  : 1", "docs/b.md - 1 perubahan", "Bob Ops <bob@example.com> - 1 commit"} {
			if !strings.Contains(out, want) {
				t.Errorf("activity table missing %q\nstdout:\n%s", want, out)
			}
		}
		if strings.Contains(out, "Alice Dev") || strings.Contains(out, "a.txt") {
			t.Errorf("activity table should exclude commits outside path filter\nstdout:\n%s", out)
		}
	})

	t.Run("numstat is opt-in and forwarded", func(t *testing.T) {
		repo := createFixtureRepo(t)
		code, out, errOut := runCLI("summary", "--repo", repo, "--format", "json")
		if code != 0 {
			t.Fatalf("default summary exit code = %d, want 0; stderr = %q", code, errOut)
		}
		doc := decodeJSONOutput(t, out)
		if doc.Filters.NumStat {
			t.Error("filters.numstat = true by default, want false")
		}
		if doc.Summary.LinesAdded != 0 || doc.Summary.LinesDeleted != 0 {
			t.Errorf("lines without --numstat = +%d/-%d, want +0/-0", doc.Summary.LinesAdded, doc.Summary.LinesDeleted)
		}

		code, out, errOut = runCLI("summary", "--repo", repo, "--format", "json", "--numstat")
		if code != 0 {
			t.Fatalf("summary --numstat exit code = %d, want 0; stderr = %q", code, errOut)
		}
		doc = decodeJSONOutput(t, out)
		if !doc.Filters.NumStat {
			t.Error("filters.numstat = false with --numstat, want true")
		}
		if doc.Summary.LinesAdded != 3 || doc.Summary.LinesDeleted != 0 {
			t.Errorf("lines with --numstat = +%d/-%d, want +3/-0", doc.Summary.LinesAdded, doc.Summary.LinesDeleted)
		}

		code, out, errOut = runCLI("activity", "--repo", repo, "--numstat")
		if code != 0 {
			t.Fatalf("activity --numstat exit code = %d, want 0; stderr = %q", code, errOut)
		}
		if !strings.Contains(out, "Total baris   : +3 / -0") {
			t.Errorf("activity --numstat missing line total\nstdout:\n%s", out)
		}
	})

	t.Run("no-merges excludes merge commits from results", func(t *testing.T) {
		repo := createMergeFixtureRepo(t)
		code, out, errOut := runCLI("summary", "--repo", repo, "--format", "json")
		if code != 0 {
			t.Fatalf("default summary exit code = %d, want 0; stderr = %q", code, errOut)
		}
		doc := decodeJSONOutput(t, out)
		if doc.Filters.NoMerges {
			t.Error("filters.no_merges = true by default, want false")
		}
		if doc.Summary.TotalCommits != 4 {
			t.Errorf("total without --no-merges = %d, want 4 (including merge)", doc.Summary.TotalCommits)
		}
		foundMerge := false
		for _, c := range doc.Summary.RecentCommits {
			if c.IsMerge {
				foundMerge = true
			}
		}
		if !foundMerge {
			t.Errorf("recent_commits should include merge commit by default")
		}

		code, out, errOut = runCLI("activity", "--repo", repo, "--format", "json", "--no-merges")
		if code != 0 {
			t.Fatalf("activity --no-merges exit code = %d, want 0; stderr = %q", code, errOut)
		}
		doc = decodeJSONOutput(t, out)
		if !doc.Filters.NoMerges {
			t.Error("filters.no_merges = false with --no-merges, want true")
		}
		if doc.Summary.TotalCommits != 3 {
			t.Errorf("total with --no-merges = %d, want 3", doc.Summary.TotalCommits)
		}
		for _, c := range doc.Summary.RecentCommits {
			if c.IsMerge {
				t.Errorf("recent_commits still contains merge commit with --no-merges: %+v", c)
			}
		}
		if len(doc.Summary.Authors) != 2 || doc.Summary.Authors[0].Name != "Alice Dev" || doc.Summary.Authors[0].CommitCount != 2 {
			t.Errorf("authors with --no-merges = %+v, want Alice Dev (2) and Bob Ops (1)", doc.Summary.Authors)
		}

		code, out, errOut = runCLI("summary", "--repo", repo, "--no-merges")
		if code != 0 {
			t.Fatalf("summary --no-merges table exit code = %d, want 0; stderr = %q", code, errOut)
		}
		if !strings.Contains(out, "Total commit  : 3") || !strings.Contains(out, "--no-merges") {
			t.Errorf("summary --no-merges table missing expected total/filter\nstdout:\n%s", out)
		}
	})
}

func TestReportFormatValidation(t *testing.T) {
	repo := createFixtureRepo(t)
	outDir := t.TempDir()

	target := filepath.Join(outDir, "markdown-report.md")
	code, out, errOut := runCLI("report", "--repo", repo, "--format", "markdown", "--color", "always", "--output", target)
	if code != 0 {
		t.Fatalf("report --format markdown exit code = %d, want 0; stderr = %q", code, errOut)
	}
	if errOut != "" {
		t.Errorf("stderr = %q, want empty", errOut)
	}
	assertNoANSI(t, "report stdout", out)
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("ReadFile(%q) error = %v", target, err)
	}
	assertNoANSI(t, "report file", string(data))
	if !strings.Contains(string(data), "# Laporan Aktivitas Repository GitVeyra") {
		t.Errorf("report file missing markdown header")
	}

	for i, format := range []string{"json", "table", "xml", ""} {
		t.Run("reject report format "+fmt.Sprintf("%d-%s", i, format), func(t *testing.T) {
			rejectedTarget := filepath.Join(outDir, fmt.Sprintf("rejected-%d.md", i))
			code, out, errOut := runCLI("report", "--repo", repo, "--format", format, "--output", rejectedTarget)
			if code != 1 {
				t.Fatalf("exit code = %d, want 1; stdout = %q; stderr = %q", code, out, errOut)
			}
			if out != "" {
				t.Errorf("stdout = %q, want empty on usage error", out)
			}
			if !strings.Contains(errOut, "[ERROR]") {
				t.Errorf("stderr should contain [ERROR], got %q", errOut)
			}
			if _, err := os.Stat(rejectedTarget); !os.IsNotExist(err) {
				t.Errorf("report file must not be created for rejected format %q, stat err = %v", format, err)
			}
		})
	}
}

func TestColorAutoDetectsNonTTYStdoutFile(t *testing.T) {
	repo := createFixtureRepo(t)
	outPath := filepath.Join(t.TempDir(), "stdout.txt")
	outFile, err := os.Create(outPath)
	if err != nil {
		t.Fatalf("os.Create(%q) error = %v", outPath, err)
	}
	var errBuf bytes.Buffer
	code := RunContext(context.Background(), []string{"summary", "--repo", repo, "--color", "auto"}, outFile, &errBuf)
	closeErr := outFile.Close()
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr = %q", code, errBuf.String())
	}
	if closeErr != nil {
		t.Fatalf("close stdout file error = %v", closeErr)
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("ReadFile(%q) error = %v", outPath, err)
	}
	out := string(data)
	assertNoANSI(t, "non-TTY file stdout", out)
	if !strings.Contains(out, "Ringkasan Repository GitVeyra") {
		t.Errorf("stdout file missing summary title\nstdout:\n%s", out)
	}
	assertNoANSI(t, "stderr", errBuf.String())
}

func TestBackwardCompatibleV100FlagsAndReadOnly(t *testing.T) {
	repo := createFixtureRepo(t)
	before := snapshotRepo(t, repo)

	code, out, errOut := runCLI("summary", "--repo", repo, "--since", "2026-12-01", "--until", "2026-12-31", "--top", "1")
	if code != 0 {
		t.Fatalf("summary v1.0 flags exit code = %d, want 0; stderr = %q", code, errOut)
	}
	if errOut != "" {
		t.Errorf("summary stderr = %q, want empty", errOut)
	}
	if !strings.Contains(out, "Total commit  : 3") || !strings.Contains(out, "a.txt (2 perubahan)") {
		t.Errorf("summary v1.0 output missing expected content\nstdout:\n%s", out)
	}
	if strings.Contains(out, "docs/b.md") {
		t.Errorf("--top 1 should limit file list to a.txt only\nstdout:\n%s", out)
	}

	reportPath := filepath.Join(t.TempDir(), "report.md")
	code, out, errOut = runCLI("report", "--repo", repo, "--since", "2026-12-01", "--until", "2026-12-31", "--top", "5", "--output", reportPath)
	if code != 0 {
		t.Fatalf("report v1.0 flags exit code = %d, want 0; stderr = %q", code, errOut)
	}
	if !strings.Contains(out, "[OK]") {
		t.Errorf("report stdout missing [OK]: %q", out)
	}
	code, _, errOut = runCLI("report", "--repo", repo, "--since", "2026-12-01", "--until", "2026-12-31", "--top", "5", "--output", reportPath)
	if code != 3 {
		t.Fatalf("report without --force on existing file exit code = %d, want 3; stderr = %q", code, errOut)
	}
	code, _, errOut = runCLI("report", "--repo", repo, "--since", "2026-12-01", "--until", "2026-12-31", "--top", "5", "--output", reportPath, "--force")
	if code != 0 {
		t.Fatalf("report --force exit code = %d, want 0; stderr = %q", code, errOut)
	}

	after := snapshotRepo(t, repo)
	if !reflect.DeepEqual(before, after) {
		t.Errorf("repository fixture changed during backward compatibility commands\nbefore: %+v\nafter:  %+v", before, after)
	}
}

func TestV11HelpListsNewFlagsAndExamples(t *testing.T) {
	flags := []string{
		"--last", "--author", "--path", "--no-merges", "--numstat",
		"--format", "--color", "--plain", "--ascii",
	}
	for _, sub := range []string{"summary", "activity", "report"} {
		t.Run(sub, func(t *testing.T) {
			code, out, errOut := runCLI(sub, "--help")
			if code != 0 {
				t.Fatalf("exit code = %d, want 0; stderr = %q", code, errOut)
			}
			if errOut != "" {
				t.Errorf("stderr = %q, want empty", errOut)
			}
			for _, want := range append([]string{"--repo", "--since", "--until", "--top", "Contoh:"}, flags...) {
				if !strings.Contains(out, want) {
					t.Errorf("%s --help missing %q\nstdout:\n%s", sub, want, out)
				}
			}
			if sub == "report" && !strings.Contains(out, "--output") || sub == "report" && !strings.Contains(out, "--force") {
				t.Errorf("report --help missing --output/--force\nstdout:\n%s", out)
			}
			if sub != "report" && (strings.Contains(out, "--output") || strings.Contains(out, "--force")) {
				t.Errorf("%s --help must not list --output/--force\nstdout:\n%s", sub, out)
			}
			assertNoANSI(t, sub+" help stdout", out)
		})
	}

	t.Run("main help lists version and new flags", func(t *testing.T) {
		code, out, errOut := runCLI("help")
		if code != 0 {
			t.Fatalf("exit code = %d, want 0; stderr = %q", code, errOut)
		}
		if errOut != "" {
			t.Errorf("stderr = %q, want empty", errOut)
		}
		for _, want := range []string{"version", "--last", "--numstat", "--format", "--color", "--plain", "--ascii", "gitveyra version"} {
			if !strings.Contains(out, want) {
				t.Errorf("help missing %q\nstdout:\n%s", want, out)
			}
		}
		assertNoANSI(t, "help stdout", out)
	})
}

func TestNoColorAndTermDumbSuppressAutoColor(t *testing.T) {
	repo := createFixtureRepo(t)
	t.Setenv("NO_COLOR", "1")
	code, out, errOut := runCLI("summary", "--repo", repo, "--color", "always")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr = %q", code, errOut)
	}
	if !strings.Contains(out, "\x1b[") {
		t.Errorf("--color always should override NO_COLOR on table format")
	}
	code, out, errOut = runCLI("summary", "--repo", repo, "--color", "never")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr = %q", code, errOut)
	}
	assertNoANSI(t, "summary --color never stdout", out)
}

func TestColorOnWritableStdoutFileNonTTYIsAutoWithoutColor(t *testing.T) {
	repo := createFixtureRepo(t)
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "xterm-256color")
	code, out, errOut := runCLI("summary", "--repo", repo)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr = %q", code, errOut)
	}
	assertNoANSI(t, "buffer stdout auto color", out)
	if !strings.Contains(out, "Ringkasan Repository GitVeyra") {
		t.Errorf("summary stdout missing title")
	}
}

func TestRepositoryErrorsExit2(t *testing.T) {
	plainDir := t.TempDir()
	bareRepo := filepath.Join(t.TempDir(), "bare.git")
	if err := os.MkdirAll(bareRepo, 0o755); err != nil {
		t.Fatal(err)
	}
	runFixtureGit(t, bareRepo, nil, "init", "--quiet", "--bare", ".")

	filePath := filepath.Join(t.TempDir(), "bukan-direktori.txt")
	if err := os.WriteFile(filePath, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		repo string
	}{
		{"missing path", filepath.Join(t.TempDir(), "tidak-ada")},
		{"path is file", filePath},
		{"not a git repository", plainDir},
		{"bare repository", bareRepo},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out, errOut := runCLI("summary", "--repo", tt.repo)
			if code != 2 {
				t.Fatalf("exit code = %d, want 2; stdout = %q; stderr = %q", code, out, errOut)
			}
			if !strings.Contains(errOut, "[ERROR]") {
				t.Errorf("stderr should contain [ERROR], got %q", errOut)
			}
			if out != "" {
				t.Errorf("stdout = %q, want empty on error", out)
			}
			assertNoANSI(t, "stderr", errOut)
		})
	}
}
