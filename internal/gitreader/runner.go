package gitreader

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const defaultTimeout = 30 * time.Second

var (
	ErrGitNotFound      = errors.New("binary Git tidak ditemukan")
	ErrNotRepository    = errors.New("bukan repository Git yang valid")
	ErrBareRepository   = errors.New("repository bare tidak didukung")
	ErrGitCommandFailed = errors.New("perintah Git gagal")
	ErrGitTimeout       = errors.New("perintah Git timeout")
	ErrGitCanceled      = errors.New("perintah Git dibatalkan")
	ErrMalformedOutput  = errors.New("output Git tidak valid")
)

type Runner struct {
	executable  string
	environment []string
	timeout     time.Duration
}

type Discovery struct {
	Root      string
	GitDir    string
	CommonDir string
}

func NewRunner() (*Runner, error) {
	executable, err := exec.LookPath("git")
	if err != nil {
		return nil, fmt.Errorf("%w: pasang Git dan pastikan binary 'git' tersedia di PATH: %v", ErrGitNotFound, err)
	}

	return &Runner{
		executable:  executable,
		environment: sanitizedEnv(),
		timeout:     defaultTimeout,
	}, nil
}

func sanitizedEnv() []string {
	base := os.Environ()
	env := make([]string, 0, len(base)+2)
	for _, entry := range base {
		name, _, ok := strings.Cut(entry, "=")
		if ok && strings.HasPrefix(strings.ToUpper(name), "GIT_") {
			continue
		}
		env = append(env, entry)
	}
	env = append(env, "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")
	return env
}

func (r *Runner) Discover(ctx context.Context, dir string) (Discovery, error) {
	out, stderr, err := r.run(ctx,
		"--no-pager", "-C", dir,
		"rev-parse", "--is-inside-work-tree", "--is-bare-repository",
	)
	if err != nil {
		if errors.Is(err, ErrGitCommandFailed) && isNotRepositoryMessage(stderr) {
			return Discovery{}, fmt.Errorf("%w: %q", ErrNotRepository, dir)
		}
		return Discovery{}, err
	}

	fields := strings.Fields(out)
	if len(fields) != 2 {
		return Discovery{}, fmt.Errorf("%w: rev-parse mengembalikan %q", ErrMalformedOutput, strings.TrimSpace(out))
	}
	insideWorkTree, ok := parseGitBool(fields[0])
	if !ok {
		return Discovery{}, fmt.Errorf("%w: nilai --is-inside-work-tree tidak dikenali %q", ErrMalformedOutput, fields[0])
	}
	isBare, ok := parseGitBool(fields[1])
	if !ok {
		return Discovery{}, fmt.Errorf("%w: nilai --is-bare-repository tidak dikenali %q", ErrMalformedOutput, fields[1])
	}
	if isBare {
		return Discovery{}, fmt.Errorf("%w: %q adalah repository bare; gunakan path ke worktree non-bare", ErrBareRepository, dir)
	}
	if !insideWorkTree {
		return Discovery{}, fmt.Errorf("%w: %q bukan berada di dalam worktree Git", ErrNotRepository, dir)
	}

	out, stderr, err = r.run(ctx,
		"--no-pager", "-C", dir,
		"rev-parse", "--show-toplevel",
	)
	if err != nil {
		if errors.Is(err, ErrGitCommandFailed) && isNotRepositoryMessage(stderr) {
			return Discovery{}, fmt.Errorf("%w: %q", ErrNotRepository, dir)
		}
		return Discovery{}, err
	}
	root := trimLineEnding(out)
	if root == "" {
		return Discovery{}, fmt.Errorf("%w: --show-toplevel mengembalikan path kosong", ErrMalformedOutput)
	}
	root = filepath.Clean(root)

	out, _, err = r.run(ctx,
		"--no-pager", "-C", root,
		"rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir",
	)
	if err != nil {
		return Discovery{}, err
	}

	lines := splitLines(out)
	if len(lines) != 2 || lines[0] == "" || lines[1] == "" {
		return Discovery{}, fmt.Errorf("%w: rev-parse --git-dir --git-common-dir mengembalikan %q", ErrMalformedOutput, out)
	}

	return Discovery{
		Root:      root,
		GitDir:    filepath.Clean(lines[0]),
		CommonDir: filepath.Clean(lines[1]),
	}, nil
}

func (r *Runner) run(ctx context.Context, args ...string) (string, string, error) {
	runCtx := ctx
	var cancel context.CancelFunc
	if r.timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, r.timeout)
		defer cancel()
	}

	cmd := exec.CommandContext(runCtx, r.executable, args...)
	cmd.Env = r.environment
	cmd.WaitDelay = 2 * time.Second

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err == nil {
		return stdout.String(), stderr.String(), nil
	}

	if ctxErr := runCtx.Err(); ctxErr != nil {
		if errors.Is(ctxErr, context.DeadlineExceeded) {
			return stdout.String(), stderr.String(), fmt.Errorf("%w: %w", ErrGitTimeout, ctxErr)
		}
		return stdout.String(), stderr.String(), fmt.Errorf("%w: %w", ErrGitCanceled, ctxErr)
	}

	stderrText := sanitizeStderr(stderr.String(), 300)
	if stderrText != "" {
		return stdout.String(), stderr.String(), fmt.Errorf("%w: git %s: %v: %s", ErrGitCommandFailed, strings.Join(args, " "), err, stderrText)
	}
	return stdout.String(), stderr.String(), fmt.Errorf("%w: git %s: %v", ErrGitCommandFailed, strings.Join(args, " "), err)
}

// sanitizeStderr netralkan karakter kontrol/baris baru berlebih dan membatasi
// panjang ringkasan stderr sebelum disisipkan ke pesan error publik, sehingga
// output Git yang malformed tidak bocor sebagai teks tak terkontrol ke layar.
func sanitizeStderr(s string, max int) string {
	var b strings.Builder
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' || r < 32 {
			b.WriteByte(' ')
		} else {
			b.WriteRune(r)
		}
	}
	result := strings.TrimSpace(b.String())
	if len(result) > max {
		result = result[:max] + "..."
	}
	return result
}

func parseGitBool(value string) (bool, bool) {
	switch value {
	case "true":
		return true, true
	case "false":
		return false, true
	default:
		return false, false
	}
}

func isNotRepositoryMessage(stderr string) bool {
	lower := strings.ToLower(stderr)
	return strings.Contains(lower, "not a git repository") ||
		strings.Contains(lower, "this operation must be run in a work tree")
}

func trimLineEnding(value string) string {
	value = strings.TrimSuffix(value, "\n")
	value = strings.TrimSuffix(value, "\r")
	return value
}

func splitLines(value string) []string {
	value = trimLineEnding(value)
	if value == "" {
		return nil
	}
	lines := strings.Split(value, "\n")
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	return lines
}
