package resolver

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/mdeaupu/gitveyra/internal/gitreader"
)

var (
	ErrPathNotFound     = errors.New("path tidak ditemukan")
	ErrPathNotDirectory = errors.New("path bukan direktori")
	ErrPathInaccessible = errors.New("path tidak dapat diakses")
)

type Target struct {
	InputPath string
	Root      string
	GitDir    string
	CommonDir string
}

type Discoverer interface {
	Discover(ctx context.Context, dir string) (gitreader.Discovery, error)
}

func Resolve(ctx context.Context, d Discoverer, input string) (Target, error) {
	if err := ctx.Err(); err != nil {
		return Target{}, fmt.Errorf("resolusi repository dibatalkan: %w", err)
	}

	if input == "" {
		input = "."
	}

	absPath, err := filepath.Abs(input)
	if err != nil {
		return Target{}, fmt.Errorf("%w: %q: %v. Periksa path yang diberikan.", ErrPathInaccessible, input, err)
	}
	absPath = filepath.Clean(absPath)

	info, err := os.Stat(absPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Target{}, fmt.Errorf("%w: %q. Periksa path --repo dan pastikan direktorinya ada.", ErrPathNotFound, absPath)
		}
		return Target{}, fmt.Errorf("%w: %q: %v. Periksa izin akses direktori.", ErrPathInaccessible, absPath, err)
	}
	if !info.IsDir() {
		return Target{}, fmt.Errorf("%w: %q. Berikan path direktori repository, bukan file.", ErrPathNotDirectory, absPath)
	}

	dirHandle, err := os.Open(absPath)
	if err != nil {
		return Target{}, fmt.Errorf("%w: %q: %v. Periksa izin akses direktori.", ErrPathInaccessible, absPath, err)
	}
	_ = dirHandle.Close()

	if err := ctx.Err(); err != nil {
		return Target{}, fmt.Errorf("resolusi repository dibatalkan: %w", err)
	}
	if d == nil {
		return Target{}, errors.New("discoverer Git tidak tersedia")
	}

	discovery, err := d.Discover(ctx, absPath)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return Target{}, fmt.Errorf("resolusi repository di %q dihentikan: %w", absPath, err)
		}
		if errors.Is(err, gitreader.ErrBareRepository) {
			return Target{}, fmt.Errorf("%q adalah repository bare: %w. GitVeyra membutuhkan working tree; gunakan path ke checkout kerja non-bare.", absPath, err)
		}
		if errors.Is(err, gitreader.ErrNotRepository) {
			return Target{}, fmt.Errorf("%q bukan repository Git yang valid: %w. Jalankan dari direktori di dalam worktree Git atau gunakan --repo DIR.", absPath, err)
		}
		return Target{}, fmt.Errorf("gagal memvalidasi repository Git di %q: %w. Pastikan Git terpasang dan path dapat diakses.", absPath, err)
	}

	if discovery.Root == "" || discovery.GitDir == "" || discovery.CommonDir == "" {
		return Target{}, fmt.Errorf("gagal memvalidasi repository Git di %q: %w: path repository tidak lengkap", absPath, gitreader.ErrMalformedOutput)
	}

	return Target{
		InputPath: absPath,
		Root:      filepath.Clean(discovery.Root),
		GitDir:    filepath.Clean(discovery.GitDir),
		CommonDir: filepath.Clean(discovery.CommonDir),
	}, nil
}
