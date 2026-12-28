package cli

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mdeaupu/gitveyra/internal/analyzer"
	"github.com/mdeaupu/gitveyra/internal/formatter"
	"github.com/mdeaupu/gitveyra/internal/gitreader"
	"github.com/mdeaupu/gitveyra/internal/resolver"
	"github.com/mdeaupu/gitveyra/internal/writer"
)

const (
	exitSuccess  = 0
	exitUsage    = 1
	exitGit      = 2
	exitWrite    = 3
	exitInternal = 4

	defaultTop        = 5
	minTop            = 1
	maxTop            = 100
	defaultOutputPath = "./gitveyra-report.md"
)

// Run menjalankan CLI menggunakan stdout dan stderr proses.
func Run(args []string) int {
	return RunContext(context.Background(), args, os.Stdout, os.Stderr)
}

// RunContext menjalankan CLI dan mengembalikan exit code kontrak MVP.
// Semua output normal ditulis ke stdout, sedangkan error ke stderr.
func RunContext(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}

	if len(args) == 0 {
		printMainHelp(stdout)
		return exitSuccess
	}

	switch args[0] {
	case "help":
		if len(args) > 1 {
			writeError(stderr, "Command help tidak menerima argumen tambahan: %q. Gunakan 'gitveyra help' tanpa argumen.", strings.Join(args[1:], " "))
			return exitUsage
		}
		printMainHelp(stdout)
		return exitSuccess
	case "-h", "--help":
		if len(args) > 1 {
			writeError(stderr, "Opsi %s tidak menerima argumen tambahan. Gunakan 'gitveyra help'.", args[0])
			return exitUsage
		}
		printMainHelp(stdout)
		return exitSuccess
	case "summary", "activity", "report":
		return runSubcommand(ctx, args[0], args[1:], stdout, stderr)
	default:
		writeError(stderr, "Command tidak dikenal: %q. Gunakan 'gitveyra help' untuk melihat daftar command yang valid.", args[0])
		return exitUsage
	}
}

func runSubcommand(ctx context.Context, name string, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("gitveyra "+name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}

	repo := fs.String("repo", ".", "path direktori repository target")
	since := fs.String("since", "", "batas bawah inklusif: YYYY-MM-DD atau RFC3339")
	until := fs.String("until", "", "batas atas eksklusif: YYYY-MM-DD atau RFC3339")
	top := fs.Int("top", defaultTop, "jumlah author dan file teratas, 1..100")

	var output *string
	var force *bool
	if name == "report" {
		output = fs.String("output", defaultOutputPath, "path file laporan Markdown di luar repository target")
		force = fs.Bool("force", false, "izinkan menimpa file regular yang sudah ada")
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printSubcommandHelp(stdout, name)
			return exitSuccess
		}
		writeError(stderr, "%v. Gunakan 'gitveyra %s --help' untuk melihat opsi dan contoh penggunaan.", err, name)
		return exitUsage
	}
	if fs.NArg() > 0 {
		writeError(stderr, "Argumen posisi tidak didukung untuk command %s: %q. Gunakan 'gitveyra %s --help' untuk melihat contoh penggunaan.", name, strings.Join(fs.Args(), " "), name)
		return exitUsage
	}
	if *top < minTop || *top > maxTop {
		writeError(stderr, "Nilai --top %d di luar rentang %d..%d. Gunakan --top dengan angka %d sampai %d.", *top, minTop, maxTop, minTop, maxTop)
		return exitUsage
	}
	if err := analyzer.ValidateFilter(*since, *until, time.Local); err != nil {
		writeError(stderr, "%v. Periksa nilai --since dan --until; gunakan YYYY-MM-DD atau RFC3339 dengan offset eksplisit dan pastikan since lebih awal daripada until.", err)
		return exitUsage
	}

	outputPath := ""
	forceValue := false
	if name == "report" {
		if *output == "" {
			writeError(stderr, "Nilai --output tidak boleh kosong. Berikan path file laporan di luar repository target, misalnya ../gitveyra-report.md.")
			return exitUsage
		}
		absOutput, err := filepath.Abs(*output)
		if err != nil {
			writeError(stderr, "Gagal menentukan path absolut --output %q: %v. Periksa path output dan izin akses direktori kerja.", *output, err)
			return exitWrite
		}
		outputPath = absOutput
		forceValue = *force
	}

	runner, err := gitreader.NewRunner()
	if err != nil {
		writeError(stderr, "%v. Pasang Git dan pastikan perintah 'git' tersedia di PATH, lalu coba lagi.", err)
		return exitGit
	}

	target, err := resolver.Resolve(ctx, runner, *repo)
	if err != nil {
		writeError(stderr, "%v. Pastikan --repo menunjuk direktori di dalam worktree Git non-bare yang dapat diakses.", err)
		return exitGit
	}

	repoInfo, commits, err := gitreader.NewReader(runner, target.Root).Read(ctx)
	if err != nil {
		writeError(stderr, "Gagal membaca metadata repository: %v. Pastikan repository tidak rusak dan Git berfungsi, lalu coba lagi.", err)
		return exitGit
	}

	summary, err := analyzer.Analyze(repoInfo, commits, analyzer.Options{
		Since:    *since,
		Until:    *until,
		Top:      *top,
		Location: time.Local,
	})
	if err != nil {
		if errors.Is(err, analyzer.ErrInvalidOptions) {
			writeError(stderr, "%v. Periksa kembali opsi --since, --until, dan --top.", err)
			return exitUsage
		}
		writeError(stderr, "Gagal menganalisis repository: %v. Coba jalankan ulang command; jika error berulang, laporkan error ini.", err)
		return exitInternal
	}

	switch name {
	case "summary":
		if err := formatter.Summary(stdout, summary); err != nil {
			writeError(stderr, "Gagal menulis ringkasan ke stdout: %v. Periksa stdout atau redirection lalu coba lagi.", err)
			return exitInternal
		}
		return exitSuccess
	case "activity":
		if err := formatter.Activity(stdout, summary); err != nil {
			writeError(stderr, "Gagal menulis aktivitas ke stdout: %v. Periksa stdout atau redirection lalu coba lagi.", err)
			return exitInternal
		}
		return exitSuccess
	case "report":
		var markdown bytes.Buffer
		if err := formatter.Markdown(&markdown, summary); err != nil {
			writeError(stderr, "Gagal membentuk laporan Markdown: %v. Coba jalankan ulang command.", err)
			return exitInternal
		}

		writtenPath, err := writer.WriteFile(writer.Request{
			RepoRoot:  target.Root,
			GitDir:    target.GitDir,
			CommonDir: target.CommonDir,
			Path:      outputPath,
			Force:     forceValue,
		}, markdown.Bytes())
		if err != nil {
			writeError(stderr, "Gagal menulis laporan Markdown: %v. Periksa lokasi --output, izin tulis, dan kebijakan --force.", err)
			return exitWrite
		}
		fmt.Fprintf(stdout, "[OK] Laporan Markdown ditulis ke: %s\n", writtenPath)
		return exitSuccess
	}

	writeError(stderr, "Command internal tidak dikenali: %s. Gunakan 'gitveyra help'.", name)
	return exitInternal
}

func writeError(w io.Writer, format string, args ...any) {
	fmt.Fprintf(w, "[ERROR] "+format+"\n", args...)
}

func printMainHelp(w io.Writer) {
	fmt.Fprint(w, `GitVeyra - Read-only Git Repository Activity Summarizer

Penggunaan:
  gitveyra <command> [flags]
  gitveyra help
  gitveyra <command> --help

Command:
  summary   Tampilkan ringkasan singkat repository
  activity  Tampilkan aktivitas commit, author, dan file
  report    Buat laporan aktivitas dalam format Markdown
  help      Tampilkan bantuan ini

Contoh:
  gitveyra summary --repo . --since 2026-01-01 --until 2026-01-31 --top 5
  gitveyra activity --repo . --top 10
  gitveyra report --repo . --output ../gitveyra-report.md
`)
}

func printSubcommandHelp(w io.Writer, name string) {
	switch name {
	case "summary":
		fmt.Fprint(w, `GitVeyra summary - Tampilkan ringkasan singkat repository

Penggunaan:
  gitveyra summary [--repo PATH] [--since DATE] [--until DATE] [--top N]

Flag:
  --repo PATH    Path direktori repository target (default ".")
  --since DATE   Batas bawah inklusif: YYYY-MM-DD atau RFC3339 dengan offset
  --until DATE   Batas atas eksklusif: YYYY-MM-DD atau RFC3339 dengan offset
  --top N        Jumlah author dan file teratas, 1..100 (default 5)

Contoh:
  gitveyra summary --repo . --since 2026-01-01 --until 2026-01-31 --top 5
`)
	case "activity":
		fmt.Fprint(w, `GitVeyra activity - Tampilkan aktivitas commit, author, dan file

Penggunaan:
  gitveyra activity [--repo PATH] [--since DATE] [--until DATE] [--top N]

Flag:
  --repo PATH    Path direktori repository target (default ".")
  --since DATE   Batas bawah inklusif: YYYY-MM-DD atau RFC3339 dengan offset
  --until DATE   Batas atas eksklusif: YYYY-MM-DD atau RFC3339 dengan offset
  --top N        Jumlah author dan file teratas, 1..100 (default 5)

Contoh:
  gitveyra activity --repo . --since 2026-01-01 --until 2026-01-31 --top 10
`)
	case "report":
		fmt.Fprint(w, `GitVeyra report - Buat laporan aktivitas dalam format Markdown

Penggunaan:
  gitveyra report [--repo PATH] [--since DATE] [--until DATE] [--top N]
                  [--output PATH] [--force]

Flag:
  --repo PATH    Path direktori repository target (default ".")
  --since DATE   Batas bawah inklusif: YYYY-MM-DD atau RFC3339 dengan offset
  --until DATE   Batas atas eksklusif: YYYY-MM-DD atau RFC3339 dengan offset
  --top N        Jumlah author dan file teratas, 1..100 (default 5)
  --output PATH  Path file laporan di luar repository target (default "./gitveyra-report.md")
  --force        Izinkan menimpa file regular yang sudah ada

Contoh:
  gitveyra report --repo . --output ../gitveyra-report.md
  gitveyra report --repo . --output ../gitveyra-report.md --force
`)
	}
}
