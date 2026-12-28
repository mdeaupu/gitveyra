package writer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

var (
	ErrEmptyPath          = errors.New("path output tidak boleh kosong")
	ErrPathNotAbsolute    = errors.New("path output harus berupa path absolut")
	ErrPathInsideRepo     = errors.New("path output berada di dalam repository target; gunakan path di luar repository, misalnya ../gitveyra-report.md")
	ErrTargetIsDirectory  = errors.New("path output berupa direktori; gunakan path file di luar repository, misalnya ../gitveyra-report.md")
	ErrTargetIsSymlink    = errors.New("path output berupa symlink; gunakan path file regular di luar repository, misalnya ../gitveyra-report.md")
	ErrTargetNotRegular   = errors.New("path output bukan file regular; --force hanya mengizinkan penimpaan file regular")
	ErrParentMissing      = errors.New("direktori induk output tidak ada; buat direktori induk terlebih dahulu")
	ErrParentNotDirectory = errors.New("path induk output bukan direktori")
	ErrFileExists         = errors.New("file output sudah ada; gunakan --force untuk menimpa")
)

type Request struct {
	RepoRoot  string
	GitDir    string
	CommonDir string
	Path      string
	Force     bool
}

// WriteFile memvalidasi lokasi output lalu menulis data secara aman.
// Path harus absolut, berada di luar repository target, bukan symlink/direktori,
// dan direktori induknya harus sudah ada.
func WriteFile(req Request, data []byte) (string, error) {
	if req.Path == "" {
		return "", ErrEmptyPath
	}
	if !filepath.IsAbs(req.Path) {
		return "", ErrPathNotAbsolute
	}

	target := filepath.Clean(req.Path)

	existing, err := os.Lstat(target)
	targetExists := false
	switch {
	case err == nil:
		targetExists = true
		if existing.Mode()&os.ModeSymlink != 0 {
			return "", ErrTargetIsSymlink
		}
		if existing.IsDir() {
			return "", ErrTargetIsDirectory
		}
		if !existing.Mode().IsRegular() {
			return "", ErrTargetNotRegular
		}
	case os.IsNotExist(err):
		// Target belum ada; pemeriksaan dilanjutkan ke direktori induk.
	default:
		return "", fmt.Errorf("writer: memeriksa target output: %w", err)
	}

	roots, err := canonicalRoots(req)
	if err != nil {
		return "", fmt.Errorf("writer: meresolusi path repository target: %w", err)
	}

	if insideRepository(target, roots) {
		return "", ErrPathInsideRepo
	}

	parent := filepath.Dir(target)
	if err := ensureParentDirectory(parent); err != nil {
		return "", err
	}

	resolvedParent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return "", fmt.Errorf("writer: meresolusi symlink direktori induk: %w", err)
	}
	resolvedTarget := filepath.Join(resolvedParent, filepath.Base(target))
	if insideRepository(resolvedTarget, roots) {
		return "", ErrPathInsideRepo
	}

	if targetExists && !req.Force {
		return "", ErrFileExists
	}

	if req.Force {
		if err := writeAtomic(resolvedParent, resolvedTarget, data); err != nil {
			return "", err
		}
		return target, nil
	}

	if err := writeExclusive(resolvedTarget, data); err != nil {
		return "", err
	}
	return target, nil
}

func canonicalRoots(req Request) ([]string, error) {
	candidates := []string{req.RepoRoot, req.GitDir, req.CommonDir}
	roots := make([]string, 0, len(candidates))
	for _, root := range candidates {
		if root == "" {
			continue
		}
		abs, err := filepath.Abs(root)
		if err != nil {
			return nil, fmt.Errorf("writer: path repository %q tidak dapat diubah ke absolut: %w", root, err)
		}
		resolved, err := filepath.EvalSymlinks(abs)
		if err != nil {
			return nil, fmt.Errorf("writer: meresolusi symlink path repository %q: %w", abs, err)
		}
		roots = append(roots, resolved)
	}
	return roots, nil
}

func ensureParentDirectory(parent string) error {
	info, err := os.Lstat(parent)
	if err != nil {
		if os.IsNotExist(err) {
			return ErrParentMissing
		}
		return fmt.Errorf("writer: memeriksa direktori induk: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		resolved, err := os.Stat(parent)
		if err != nil {
			if os.IsNotExist(err) {
				return ErrParentMissing
			}
			return fmt.Errorf("writer: memeriksa direktori induk: %w", err)
		}
		if !resolved.IsDir() {
			return ErrParentNotDirectory
		}
		return nil
	}
	if !info.IsDir() {
		return ErrParentNotDirectory
	}
	return nil
}

func insideRepository(target string, roots []string) bool {
	for _, root := range roots {
		if pathWithin(root, target) {
			return true
		}
	}
	return false
}

func pathWithin(root, target string) bool {
	if root == "" || target == "" {
		return false
	}
	root = filepath.Clean(root)
	target = filepath.Clean(target)

	if runtime.GOOS == "windows" {
		rootVol := filepath.VolumeName(root)
		targetVol := filepath.VolumeName(target)
		if !strings.EqualFold(rootVol, targetVol) {
			return false
		}
	}

	rel, err := filepath.Rel(root, target)
	if err != nil {
		// Misalnya beda volume drive Windows: dianggap di luar repository.
		return false
	}
	if runtime.GOOS == "windows" {
		rel = strings.ToLower(rel)
	}
	if rel == "." || rel == "" {
		return true
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return false
	}
	if filepath.IsAbs(rel) {
		return false
	}
	return true
}

func writeExclusive(target string, data []byte) error {
	f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if os.IsExist(err) {
			return ErrFileExists
		}
		return fmt.Errorf("writer: membuat file output: %w", err)
	}
	removeOnError := true
	defer func() {
		if removeOnError {
			_ = os.Remove(target)
		}
	}()

	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return fmt.Errorf("writer: menulis file output: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("writer: menutup file output: %w", err)
	}
	removeOnError = false
	return nil
}

func writeAtomic(dir, target string, data []byte) error {
	tmp, err := os.CreateTemp(dir, ".gitveyra-*.tmp")
	if err != nil {
		return fmt.Errorf("writer: membuat file sementara: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("writer: menulis file sementara: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("writer: menutup file sementara: %w", err)
	}
	_ = os.Chmod(tmpName, 0o644)
	if err := os.Rename(tmpName, target); err != nil {
		return fmt.Errorf("writer: mengganti file output: %w", err)
	}
	cleanup = false
	return nil
}
