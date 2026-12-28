package writer

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func setup(t *testing.T) (repoDir, commonDir, outDir string) {
	t.Helper()
	repoDir = t.TempDir()
	commonDir = t.TempDir()
	outDir = t.TempDir()
	if err := os.MkdirAll(filepath.Join(repoDir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	return repoDir, commonDir, outDir
}

func requestFor(repoDir, commonDir, path string, force bool) Request {
	return Request{
		RepoRoot:  repoDir,
		GitDir:    filepath.Join(repoDir, ".git"),
		CommonDir: commonDir,
		Path:      path,
		Force:     force,
	}
}

func TestWriteNewFile(t *testing.T) {
	repoDir, commonDir, outDir := setup(t)
	target := filepath.Join(outDir, "report.md")
	data := []byte("# Laporan\n\nisi laporan\n")

	written, err := WriteFile(requestFor(repoDir, commonDir, target, false), data)
	if err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	if written != filepath.Clean(target) {
		t.Errorf("writtenPath = %q, want %q", written, filepath.Clean(target))
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(data) {
		t.Errorf("file content = %q, want %q", got, data)
	}
	entries, err := os.ReadDir(outDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("expected only report file in output dir, got %d entries", len(entries))
	}
}

func TestExistingFileRejectedWithoutForceAndContentUnchanged(t *testing.T) {
	repoDir, commonDir, outDir := setup(t)
	target := filepath.Join(outDir, "report.md")
	oldContent := []byte("isi lama")
	if err := os.WriteFile(target, oldContent, 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := WriteFile(requestFor(repoDir, commonDir, target, false), []byte("isi baru"))
	if err == nil {
		t.Fatal("expected error when target exists without force")
	}
	if !errors.Is(err, ErrFileExists) {
		t.Errorf("error = %v, want ErrFileExists", err)
	}
	if !strings.Contains(err.Error(), "--force") {
		t.Errorf("error should suggest --force, got: %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(oldContent) {
		t.Errorf("existing file was modified: got %q, want %q", got, oldContent)
	}
}

func TestForceOverwritesRegularFileAtomically(t *testing.T) {
	repoDir, commonDir, outDir := setup(t)
	target := filepath.Join(outDir, "report.md")
	if err := os.WriteFile(target, []byte("isi lama"), 0o644); err != nil {
		t.Fatal(err)
	}
	newContent := []byte("isi baru yang lebih panjang")

	written, err := WriteFile(requestFor(repoDir, commonDir, target, true), newContent)
	if err != nil {
		t.Fatalf("WriteFile with force failed: %v", err)
	}
	if written != filepath.Clean(target) {
		t.Errorf("writtenPath = %q, want %q", written, filepath.Clean(target))
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(newContent) {
		t.Errorf("file content = %q, want %q", got, newContent)
	}
	entries, err := os.ReadDir(outDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Errorf("temporary file left behind: %s", entry.Name())
		}
	}
}

func TestDirectoryTargetRejected(t *testing.T) {
	repoDir, commonDir, outDir := setup(t)
	target := filepath.Join(outDir, "existing-dir")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}

	for _, force := range []bool{false, true} {
		_, err := WriteFile(requestFor(repoDir, commonDir, target, force), []byte("data"))
		if err == nil {
			t.Fatalf("force=%v: expected error for directory target", force)
		}
		if !errors.Is(err, ErrTargetIsDirectory) {
			t.Errorf("force=%v: error = %v, want ErrTargetIsDirectory", force, err)
		}
	}
}

func TestMissingParentDirectoryRejected(t *testing.T) {
	repoDir, commonDir, outDir := setup(t)
	target := filepath.Join(outDir, "missing", "report.md")

	_, err := WriteFile(requestFor(repoDir, commonDir, target, false), []byte("data"))
	if err == nil {
		t.Fatal("expected error for missing parent directory")
	}
	if !errors.Is(err, ErrParentMissing) {
		t.Errorf("error = %v, want ErrParentMissing", err)
	}
	if _, statErr := os.Stat(filepath.Join(outDir, "missing")); !os.IsNotExist(statErr) {
		t.Errorf("writer must not create parent directory automatically")
	}
}

func TestTargetInsideRepoRootRejectedEvenWithForce(t *testing.T) {
	repoDir, commonDir, outDir := setup(t)
	_ = outDir
	for _, force := range []bool{false, true} {
		target := filepath.Join(repoDir, "gitveyra-report.md")
		_, err := WriteFile(requestFor(repoDir, commonDir, target, force), []byte("data"))
		if err == nil {
			t.Fatalf("force=%v: expected error for target inside RepoRoot", force)
		}
		if !errors.Is(err, ErrPathInsideRepo) {
			t.Errorf("force=%v: error = %v, want ErrPathInsideRepo", force, err)
		}
		if !strings.Contains(err.Error(), "../gitveyra-report.md") {
			t.Errorf("error should suggest path outside repository, got: %v", err)
		}
		if _, statErr := os.Stat(target); !os.IsNotExist(statErr) {
			t.Errorf("force=%v: target file must not be created inside repository", force)
		}
	}
}

func TestTargetInsideGitDirAndCommonDirRejectedEvenWithForce(t *testing.T) {
	repoDir, commonDir, outDir := setup(t)
	_ = outDir
	gitTarget := filepath.Join(repoDir, ".git", "report.md")
	commonTarget := filepath.Join(commonDir, "report.md")
	for name, target := range map[string]string{"GitDir": gitTarget, "CommonDir": commonTarget} {
		_, err := WriteFile(requestFor(repoDir, commonDir, target, true), []byte("data"))
		if err == nil {
			t.Fatalf("%s: expected error", name)
		}
		if !errors.Is(err, ErrPathInsideRepo) {
			t.Errorf("%s: error = %v, want ErrPathInsideRepo", name, err)
		}
	}
}

func TestPathMustBeAbsoluteAndNonEmpty(t *testing.T) {
	repoDir, commonDir, outDir := setup(t)
	if _, err := WriteFile(requestFor(repoDir, commonDir, "", false), []byte("data")); !errors.Is(err, ErrEmptyPath) {
		t.Errorf("empty path error = %v, want ErrEmptyPath", err)
	}
	_ = outDir
	relPath := filepath.Join("relative-dir", "report.md")
	if _, err := WriteFile(requestFor(repoDir, commonDir, relPath, false), []byte("data")); !errors.Is(err, ErrPathNotAbsolute) {
		t.Errorf("relative path error = %v, want ErrPathNotAbsolute", err)
	}
}

func TestParentIsRegularFileRejected(t *testing.T) {
	repoDir, commonDir, outDir := setup(t)
	parentFile := filepath.Join(outDir, "not-a-dir")
	if err := os.WriteFile(parentFile, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(parentFile, "report.md")
	_, err := WriteFile(requestFor(repoDir, commonDir, target, false), []byte("data"))
	if err == nil {
		t.Fatal("expected error when parent is a regular file")
	}
}

func TestSymlinkTargetRejected(t *testing.T) {
	repoDir, commonDir, outDir := setup(t)
	realFile := filepath.Join(outDir, "real.txt")
	if err := os.WriteFile(realFile, []byte("asli"), 0o644); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(outDir, "link.md")
	if err := os.Symlink(realFile, linkPath); err != nil {
		t.Skipf("symlink not supported in environment: %v", err)
	}

	for _, force := range []bool{false, true} {
		_, err := WriteFile(requestFor(repoDir, commonDir, linkPath, force), []byte("baru"))
		if err == nil {
			t.Fatalf("force=%v: expected error for symlink target", force)
		}
		if !errors.Is(err, ErrTargetIsSymlink) {
			t.Errorf("force=%v: error = %v, want ErrTargetIsSymlink", force, err)
		}
	}
	got, err := os.ReadFile(realFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "asli" {
		t.Errorf("symlink target content changed: %q", got)
	}
}

func TestSymlinkParentPointingInsideRepoRejected(t *testing.T) {
	repoDir, commonDir, outDir := setup(t)
	linkDir := filepath.Join(outDir, "repo-link")
	if err := os.Symlink(repoDir, linkDir); err != nil {
		t.Skipf("symlink not supported in environment: %v", err)
	}
	target := filepath.Join(linkDir, "report.md")
	_, err := WriteFile(requestFor(repoDir, commonDir, target, true), []byte("data"))
	if err == nil {
		t.Fatal("expected error for symlinked parent resolving into repository")
	}
	if !errors.Is(err, ErrPathInsideRepo) {
		t.Errorf("error = %v, want ErrPathInsideRepo", err)
	}
	if _, statErr := os.Stat(filepath.Join(repoDir, "report.md")); !os.IsNotExist(statErr) {
		t.Errorf("target file must not be created inside repository via symlink")
	}
}

func TestWindowsContainmentCaseInsensitive(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("case-insensitive containment applies to Windows")
	}
	repoDir, commonDir, outDir := setup(t)
	_ = outDir
	upperRepo := strings.ToUpper(repoDir)
	target := filepath.Join(upperRepo, "report.md")
	_, err := WriteFile(requestFor(repoDir, commonDir, target, true), []byte("data"))
	if err == nil {
		t.Fatal("expected case-insensitive containment to reject target inside repo")
	}
	if !errors.Is(err, ErrPathInsideRepo) {
		t.Errorf("error = %v, want ErrPathInsideRepo", err)
	}
}
