package cli

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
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
