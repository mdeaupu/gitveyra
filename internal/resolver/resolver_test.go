package resolver_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mdeaupu/gitveyra/internal/gitreader"
	"github.com/mdeaupu/gitveyra/internal/resolver"
)

type mockDiscoverer struct {
	discovery gitreader.Discovery
	err       error
	calls     int
	gotDir    string
	gotCtx    context.Context
}

func (m *mockDiscoverer) Discover(ctx context.Context, dir string) (gitreader.Discovery, error) {
	m.calls++
	m.gotCtx = ctx
	m.gotDir = dir
	if m.err != nil {
		return gitreader.Discovery{}, m.err
	}
	return m.discovery, nil
}

func newRealRunner(t *testing.T) *gitreader.Runner {
	t.Helper()
	runner, err := gitreader.NewRunner()
	if err != nil {
		t.Fatalf("NewRunner() error = %v", err)
	}
	return runner
}

func absClean(t *testing.T, path string) string {
	t.Helper()
	abs, err := filepath.Abs(path)
	if err != nil {
		t.Fatalf("filepath.Abs(%q) error = %v", path, err)
	}
	return filepath.Clean(abs)
}

func normalizeExpectedPath(t *testing.T, path string) string {
	t.Helper()
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return filepath.Clean(resolved)
	}
	return absClean(t, path)
}

func assertSamePath(t *testing.T, label, got, want string) {
	t.Helper()
	got = filepath.Clean(got)
	want = filepath.Clean(want)
	same := got == want
	if runtime.GOOS == "windows" {
		same = strings.EqualFold(got, want)
	}
	if !same {
		t.Errorf("%s = %q, want %q", label, got, want)
	}
}

func testGitEnv() []string {
	base := os.Environ()
	env := make([]string, 0, len(base)+1)
	for _, entry := range base {
		name, _, ok := strings.Cut(entry, "=")
		if ok && strings.HasPrefix(strings.ToUpper(name), "GIT_") {
			continue
		}
		env = append(env, entry)
	}
	return append(env, "GIT_TERMINAL_PROMPT=0")
}

func runTestGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = testGitEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func initRepository(t *testing.T, dir string, bare bool) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%q) error = %v", dir, err)
	}
	if bare {
		runTestGit(t, dir, "init", "--quiet", "--bare", ".")
		return
	}
	runTestGit(t, dir, "init", "--quiet", "--initial-branch=main", ".")
}

func assertTargetPaths(t *testing.T, target resolver.Target, wantInput, wantRoot string) {
	t.Helper()
	wantInput = normalizeExpectedPath(t, wantInput)
	wantRoot = normalizeExpectedPath(t, wantRoot)
	assertSamePath(t, "InputPath", target.InputPath, wantInput)
	assertSamePath(t, "Root", target.Root, wantRoot)
	assertSamePath(t, "GitDir", target.GitDir, filepath.Join(wantRoot, ".git"))
	assertSamePath(t, "CommonDir", target.CommonDir, filepath.Join(wantRoot, ".git"))
}

func TestResolveValidRootAndSubdirectory(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo")
	initRepository(t, repo, false)
	subDir := filepath.Join(repo, "nested", "dir")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%q) error = %v", subDir, err)
	}

	runner := newRealRunner(t)
	ctx := context.Background()

	t.Run("root", func(t *testing.T) {
		target, err := resolver.Resolve(ctx, runner, repo)
		if err != nil {
			t.Fatalf("Resolve() error = %v", err)
		}
		assertTargetPaths(t, target, absClean(t, repo), absClean(t, repo))
	})

	t.Run("subdirectory", func(t *testing.T) {
		target, err := resolver.Resolve(ctx, runner, subDir)
		if err != nil {
			t.Fatalf("Resolve() error = %v", err)
		}
		assertTargetPaths(t, target, absClean(t, subDir), absClean(t, repo))
	})
}

func TestResolvePathWithSpaces(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo with spaces")
	initRepository(t, repo, false)
	subDir := filepath.Join(repo, "sub dir", "inner folder")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%q) error = %v", subDir, err)
	}

	runner := newRealRunner(t)
	ctx := context.Background()

	rootTarget, err := resolver.Resolve(ctx, runner, repo)
	if err != nil {
		t.Fatalf("Resolve(root) error = %v", err)
	}
	assertTargetPaths(t, rootTarget, absClean(t, repo), absClean(t, repo))

	subTarget, err := resolver.Resolve(ctx, runner, subDir)
	if err != nil {
		t.Fatalf("Resolve(subdir) error = %v", err)
	}
	assertTargetPaths(t, subTarget, absClean(t, subDir), absClean(t, repo))
}

func TestResolveEmptyPathUsesCurrentDirectory(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo-default")
	initRepository(t, repo, false)
	t.Chdir(repo)

	target, err := resolver.Resolve(context.Background(), newRealRunner(t), "")
	if err != nil {
		t.Fatalf("Resolve(\"\") error = %v", err)
	}
	assertTargetPaths(t, target, absClean(t, repo), absClean(t, repo))
}

func TestResolvePathNotFound(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist")

	_, err := resolver.Resolve(context.Background(), newRealRunner(t), missing)
	if err == nil {
		t.Fatal("Resolve() error = nil, want error")
	}
	if !errors.Is(err, resolver.ErrPathNotFound) {
		t.Fatalf("errors.Is(err, ErrPathNotFound) = false; err = %v", err)
	}
}

func TestResolvePathIsFile(t *testing.T) {
	filePath := filepath.Join(t.TempDir(), "not-a-directory.txt")
	if err := os.WriteFile(filePath, []byte("content"), 0o644); err != nil {
		t.Fatalf("WriteFile(%q) error = %v", filePath, err)
	}

	_, err := resolver.Resolve(context.Background(), newRealRunner(t), filePath)
	if err == nil {
		t.Fatal("Resolve() error = nil, want error")
	}
	if !errors.Is(err, resolver.ErrPathNotDirectory) {
		t.Fatalf("errors.Is(err, ErrPathNotDirectory) = false; err = %v", err)
	}
}

func TestResolveNonGitDirectory(t *testing.T) {
	plainDir := filepath.Join(t.TempDir(), "plain-folder")
	if err := os.MkdirAll(plainDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%q) error = %v", plainDir, err)
	}

	_, err := resolver.Resolve(context.Background(), newRealRunner(t), plainDir)
	if err == nil {
		t.Fatal("Resolve() error = nil, want error")
	}
	if !errors.Is(err, gitreader.ErrNotRepository) {
		t.Fatalf("errors.Is(err, gitreader.ErrNotRepository) = false; err = %v", err)
	}
}

func TestResolveBareRepositoryRejected(t *testing.T) {
	bareRepo := filepath.Join(t.TempDir(), "bare.git")
	initRepository(t, bareRepo, true)

	_, err := resolver.Resolve(context.Background(), newRealRunner(t), bareRepo)
	if err == nil {
		t.Fatal("Resolve() error = nil, want bare repository error")
	}
	if !errors.Is(err, gitreader.ErrBareRepository) {
		t.Fatalf("errors.Is(err, gitreader.ErrBareRepository) = false; err = %v", err)
	}
}

func TestResolveMockDiscovererError(t *testing.T) {
	dir := t.TempDir()
	wantErr := errors.New("mock discovery gagal")
	mock := &mockDiscoverer{err: wantErr}

	target, err := resolver.Resolve(context.Background(), mock, dir)
	if err == nil {
		t.Fatal("Resolve() error = nil, want error")
	}
	if !errors.Is(err, wantErr) {
		t.Fatalf("errors.Is(err, mock error) = false; err = %v", err)
	}
	if target != (resolver.Target{}) {
		t.Fatalf("Resolve() target = %+v, want zero value", target)
	}
	if mock.calls != 1 {
		t.Fatalf("mock Discover calls = %d, want 1", mock.calls)
	}
	assertSamePath(t, "discover dir", mock.gotDir, absClean(t, dir))
	if mock.gotCtx == nil {
		t.Fatal("mock Discover context = nil, want non-nil")
	}
}

func TestResolveContextCancelled(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	mock := &mockDiscoverer{
		discovery: gitreader.Discovery{
			Root:      dir,
			GitDir:    filepath.Join(dir, ".git"),
			CommonDir: filepath.Join(dir, ".git"),
		},
	}

	_, err := resolver.Resolve(ctx, mock, dir)
	if err == nil {
		t.Fatal("Resolve() error = nil, want context cancellation error")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("errors.Is(err, context.Canceled) = false; err = %v", err)
	}
}

func TestResolveNormalizesDiscoveredPaths(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "repo")
	gitDir := filepath.Join(root, ".git")
	sep := string(os.PathSeparator)

	mock := &mockDiscoverer{
		discovery: gitreader.Discovery{
			Root:      root + sep + "sub" + sep + "..",
			GitDir:    gitDir + sep,
			CommonDir: gitDir + sep + "." + sep,
		},
	}

	target, err := resolver.Resolve(context.Background(), mock, dir)
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	assertSamePath(t, "Root", target.Root, root)
	assertSamePath(t, "GitDir", target.GitDir, gitDir)
	assertSamePath(t, "CommonDir", target.CommonDir, gitDir)
}
