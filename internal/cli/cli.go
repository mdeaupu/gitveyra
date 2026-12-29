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
	"runtime/debug"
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

// Version adalah versi CLI GitVeyra. Dapat dioverride saat build dengan
// -ldflags "-X github.com/mdeaupu/gitveyra/internal/cli.Version=<versi>".
var (
	Version = "1.0.0"
	Commit  = ""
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
	case "version":
		return runVersion(args[1:], stdout, stderr)
	case "summary", "activity", "report":
		return runSubcommand(ctx, args[0], args[1:], stdout, stderr)
	default:
		writeError(stderr, "Command tidak dikenal: %q. Gunakan 'gitveyra help' untuk melihat daftar command yang valid.", args[0])
		return exitUsage
	}
}

func runVersion(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("gitveyra version", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			if fs.NArg() > 0 {
				writeError(stderr, "Command version tidak menerima argumen tambahan: %q. Gunakan 'gitveyra version'.", strings.Join(fs.Args(), " "))
				return exitUsage
			}
			printVersionHelp(stdout)
			return exitSuccess
		}
		writeError(stderr, "%v. Gunakan 'gitveyra version' tanpa argumen tambahan.", err)
		return exitUsage
	}
	if fs.NArg() > 0 {
		writeError(stderr, "Command version tidak menerima argumen tambahan: %q. Gunakan 'gitveyra version'.", strings.Join(fs.Args(), " "))
		return exitUsage
	}

	fmt.Fprintf(stdout, "gitveyra %s\n", versionLine())
	return exitSuccess
}

func versionLine() string {
	version := Version
	commit := Commit
	if version == "" {
		version = buildInfoVersion()
	}
	if version == "" {
		version = "unknown"
	}
	if commit == "" {
		commit = buildInfoRevision()
	}
	if commit == "" {
		return version
	}
	return fmt.Sprintf("%s (commit %s)", version, commit)
}

func buildInfoVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok || info == nil {
		return ""
	}
	if v := info.Main.Version; v != "" && v != "(devel)" {
		return v
	}
	return ""
}

func buildInfoRevision() string {
	info, ok := debug.ReadBuildInfo()
	if !ok || info == nil {
		return ""
	}
	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" && setting.Value != "" {
			rev := setting.Value
			if len(rev) > 12 {
				rev = rev[:12]
			}
			return rev
		}
	}
	return ""
}

func runSubcommand(ctx context.Context, name string, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("gitveyra "+name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}

	defaultFormat := string(formatter.FormatTable)
	if name == "report" {
		defaultFormat = string(formatter.FormatMarkdown)
	}

	repo := fs.String("repo", ".", "path direktori repository target")
	since := fs.String("since", "", "batas bawah inklusif: YYYY-MM-DD atau RFC3339")
	until := fs.String("until", "", "batas atas eksklusif: YYYY-MM-DD atau RFC3339")
	last := fs.String("last", "", "rentang N hari terakhir: <N>d, mis. 7d (tidak bisa digabung --since/--until)")
	author := fs.String("author", "", "filter substring case-sensitive pada nama atau email author")
	pathFilter := fs.String("path", "", "filter pathspec file atau direktori")
	noMerges := fs.Bool("no-merges", false, "kecualikan merge commit dari hasil")
	numstat := fs.Bool("numstat", false, "hitung statistik baris ditambahkan/dihapus (opt-in)")
	top := fs.Int("top", defaultTop, "jumlah author dan file teratas, 1..100")
	format := fs.String("format", defaultFormat, "format output: table, json, atau markdown")
	color := fs.String("color", string(formatter.ColorAuto), "kebijakan warna ANSI: auto, always, atau never")
	plain := fs.Bool("plain", false, "paksa output tanpa warna dan karakter Unicode")
	ascii := fs.Bool("ascii", false, "paksa output hanya karakter ASCII")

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
	formatValue, err := validateFormat(name, *format)
	if err != nil {
		writeError(stderr, "%v", err)
		return exitUsage
	}
	colorValue, err := validateColor(*color)
	if err != nil {
		writeError(stderr, "%v", err)
		return exitUsage
	}
	if err := validatePathFilter(*pathFilter); err != nil {
		writeError(stderr, "%v. Periksa nilai --path; gunakan pathspec relatif repository tanpa karakter NUL.", err)
		return exitUsage
	}
	if err := analyzer.ValidateFilterWithLast(*since, *until, *last, time.Local); err != nil {
		writeError(stderr, "%v. Periksa nilai --since, --until, dan --last; gunakan YYYY-MM-DD atau RFC3339 dengan offset eksplisit, pastikan since lebih awal daripada until, dan jangan gabungkan --last dengan --since/--until.", err)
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

	repoInfo, commits, err := gitreader.NewReader(runner, target.Root).ReadWithOptions(ctx, gitreader.ReadOptions{
		NumStat: *numstat,
		Path:    *pathFilter,
	})
	if err != nil {
		writeError(stderr, "Gagal membaca metadata repository: %v. Pastikan repository tidak rusak dan Git berfungsi, lalu coba lagi.", err)
		return exitGit
	}

	summary, err := analyzer.Analyze(repoInfo, commits, analyzer.Options{
		Since:    *since,
		Until:    *until,
		Last:     *last,
		Author:   *author,
		Path:     *pathFilter,
		NoMerges: *noMerges,
		NumStat:  *numstat,
		Top:      *top,
		Location: time.Local,
	})
	if err != nil {
		if errors.Is(err, analyzer.ErrInvalidOptions) {
			writeError(stderr, "%v. Periksa kembali opsi --since, --until, --last, --top, --format, dan --color.", err)
			return exitUsage
		}
		writeError(stderr, "Gagal menganalisis repository: %v. Coba jalankan ulang command; jika error berulang, laporkan error ini.", err)
		return exitInternal
	}

	renderOpts := formatter.RenderOptions{
		Format: formatValue,
		Color:  colorValue,
		Plain:  *plain,
		ASCII:  *ascii,
	}
	renderOpts.UseColor = formatter.ResolveColor(renderOpts, isTTYWriter(stdout), os.Getenv("NO_COLOR"), os.Getenv("TERM"))

	switch name {
	case "summary":
		if err := formatter.SummaryWithOptions(stdout, summary, renderOpts); err != nil {
			writeError(stderr, "Gagal menulis ringkasan ke stdout: %v. Periksa stdout atau redirection lalu coba lagi.", err)
			return exitInternal
		}
		return exitSuccess
	case "activity":
		if err := formatter.ActivityWithOptions(stdout, summary, renderOpts); err != nil {
			writeError(stderr, "Gagal menulis aktivitas ke stdout: %v. Periksa stdout atau redirection lalu coba lagi.", err)
			return exitInternal
		}
		return exitSuccess
	case "report":
		renderOpts.Format = formatter.FormatMarkdown
		var markdown bytes.Buffer
		if err := formatter.MarkdownWithOptions(&markdown, summary, renderOpts); err != nil {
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

func validateFormat(command, value string) (formatter.Format, error) {
	switch value {
	case string(formatter.FormatTable):
		if command == "report" {
			return "", fmt.Errorf("Nilai --format %q tidak didukung untuk report; laporan file selalu Markdown. Gunakan --format markdown atau hapus --format.", value)
		}
		return formatter.FormatTable, nil
	case string(formatter.FormatJSON):
		if command == "report" {
			return "", fmt.Errorf("Nilai --format %q tidak didukung untuk report; laporan file selalu Markdown. Gunakan --format markdown atau hapus --format.", value)
		}
		return formatter.FormatJSON, nil
	case string(formatter.FormatMarkdown):
		return formatter.FormatMarkdown, nil
	default:
		if command == "report" {
			return "", fmt.Errorf("Nilai --format %q tidak dikenal. Untuk report, gunakan --format markdown atau hapus --format.", value)
		}
		return "", fmt.Errorf("Nilai --format %q tidak dikenal. Gunakan --format table, json, atau markdown.", value)
	}
}

func validatePathFilter(value string) error {
	if value == "" {
		return nil
	}
	if strings.ContainsRune(value, '\x00') {
		return errors.New("nilai --path mengandung karakter NUL")
	}
	if strings.TrimSpace(strings.ReplaceAll(value, `\`, "/")) == "" {
		return errors.New("nilai --path hanya berisi whitespace")
	}
	return nil
}

func validateColor(value string) (formatter.ColorMode, error) {
	switch value {
	case string(formatter.ColorAuto):
		return formatter.ColorAuto, nil
	case string(formatter.ColorAlways):
		return formatter.ColorAlways, nil
	case string(formatter.ColorNever):
		return formatter.ColorNever, nil
	default:
		return "", fmt.Errorf("Nilai --color %q tidak dikenal. Gunakan --color auto, always, atau never.", value)
	}
}

// isTTYWriter mendeteksi apakah writer adalah terminal. Type assertion ke
// *os.File memastikan buffer/test writer dianggap non-TTY.
func isTTYWriter(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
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
  version   Tampilkan versi GitVeyra
  help      Tampilkan bantuan ini

Flag umum (lihat '<command> --help' untuk detail dan flag khusus report):
  --repo PATH       Path direktori repository target (default ".")
  --since DATE      Batas bawah inklusif: YYYY-MM-DD atau RFC3339 dengan offset
  --until DATE      Batas atas eksklusif: YYYY-MM-DD atau RFC3339 dengan offset
  --last ND         Rentang N hari terakhir, mis. 7d (tidak bisa digabung --since/--until)
  --author PATTERN  Filter substring case-sensitive pada nama atau email author
  --path PATHSPEC   Filter hanya commit yang menyentuh path ini
  --no-merges       Kecualikan merge commit dari hasil
  --numstat         Hitung statistik baris ditambahkan/dihapus (opt-in)
  --top N           Jumlah author dan file teratas, 1..100 (default 5)
  --format FORMAT   Format output: table, json, atau markdown (report: markdown saja)
  --color WHEN      Kebijakan warna ANSI: auto, always, atau never (default "auto")
  --plain           Paksa output tanpa warna dan karakter Unicode
  --ascii           Paksa output hanya karakter ASCII

Contoh:
  gitveyra summary --repo . --last 7d --top 5
  gitveyra summary --repo . --since 2026-01-01 --until 2026-01-31 --format json
  gitveyra activity --repo . --author Alice --path src/ --no-merges --numstat
  gitveyra activity --repo . --last 7d --format markdown --plain
  gitveyra report --repo . --output ../gitveyra-report.md
  gitveyra version
`)
}

func printVersionHelp(w io.Writer) {
	fmt.Fprint(w, `GitVeyra version - Tampilkan versi GitVeyra

Penggunaan:
  gitveyra version

Flag:
  (tidak ada flag; --help menampilkan bantuan ini)

Contoh:
  gitveyra version
`)
}

func printSubcommandHelp(w io.Writer, name string) {
	switch name {
	case "summary":
		fmt.Fprint(w, `GitVeyra summary - Tampilkan ringkasan singkat repository

Penggunaan:
  gitveyra summary [--repo PATH] [--since DATE] [--until DATE] [--last ND]
                   [--author PATTERN] [--path PATHSPEC] [--no-merges]
                   [--numstat] [--top N] [--format FORMAT] [--color WHEN]
                   [--plain] [--ascii]

Flag:
  --repo PATH       Path direktori repository target (default ".")
  --since DATE      Batas bawah inklusif: YYYY-MM-DD atau RFC3339 dengan offset
  --until DATE      Batas atas eksklusif: YYYY-MM-DD atau RFC3339 dengan offset
  --last ND         Rentang N hari terakhir, mis. 7d (tidak bisa digabung --since/--until)
  --author PATTERN  Filter substring case-sensitive pada nama atau email author
  --path PATHSPEC   Filter hanya commit yang menyentuh path ini
  --no-merges       Kecualikan merge commit dari hasil
  --numstat         Hitung statistik baris ditambahkan/dihapus (opt-in)
  --top N           Jumlah author dan file teratas, 1..100 (default 5)
  --format FORMAT   Format output: table, json, atau markdown (default "table")
  --color WHEN      Kebijakan warna ANSI: auto, always, atau never (default "auto")
  --plain           Paksa output tanpa warna dan karakter Unicode
  --ascii           Paksa output hanya karakter ASCII

Contoh:
  gitveyra summary --repo . --since 2026-01-01 --until 2026-01-31 --top 5
  gitveyra summary --repo . --last 7d --format json
  gitveyra summary --repo . --author Alice --path src/ --no-merges --numstat
`)
	case "activity":
		fmt.Fprint(w, `GitVeyra activity - Tampilkan aktivitas commit, author, dan file

Penggunaan:
  gitveyra activity [--repo PATH] [--since DATE] [--until DATE] [--last ND]
                    [--author PATTERN] [--path PATHSPEC] [--no-merges]
                    [--numstat] [--top N] [--format FORMAT] [--color WHEN]
                    [--plain] [--ascii]

Flag:
  --repo PATH       Path direktori repository target (default ".")
  --since DATE      Batas bawah inklusif: YYYY-MM-DD atau RFC3339 dengan offset
  --until DATE      Batas atas eksklusif: YYYY-MM-DD atau RFC3339 dengan offset
  --last ND         Rentang N hari terakhir, mis. 7d (tidak bisa digabung --since/--until)
  --author PATTERN  Filter substring case-sensitive pada nama atau email author
  --path PATHSPEC   Filter hanya commit yang menyentuh path ini
  --no-merges       Kecualikan merge commit dari hasil
  --numstat         Hitung statistik baris ditambahkan/dihapus (opt-in)
  --top N           Jumlah author dan file teratas, 1..100 (default 5)
  --format FORMAT   Format output: table, json, atau markdown (default "table")
  --color WHEN      Kebijakan warna ANSI: auto, always, atau never (default "auto")
  --plain           Paksa output tanpa warna dan karakter Unicode
  --ascii           Paksa output hanya karakter ASCII

Contoh:
  gitveyra activity --repo . --since 2026-01-01 --until 2026-01-31 --top 10
  gitveyra activity --repo . --last 7d --format markdown
  gitveyra activity --repo . --no-merges --numstat --ascii
`)
	case "version":
		printVersionHelp(w)
	case "report":
		fmt.Fprint(w, `GitVeyra report - Buat laporan aktivitas dalam format Markdown

Penggunaan:
  gitveyra report [--repo PATH] [--since DATE] [--until DATE] [--last ND]
                  [--author PATTERN] [--path PATHSPEC] [--no-merges]
                  [--numstat] [--top N] [--format markdown] [--color WHEN]
                  [--plain] [--ascii] [--output PATH] [--force]

Flag:
  --repo PATH       Path direktori repository target (default ".")
  --since DATE      Batas bawah inklusif: YYYY-MM-DD atau RFC3339 dengan offset
  --until DATE      Batas atas eksklusif: YYYY-MM-DD atau RFC3339 dengan offset
  --last ND         Rentang N hari terakhir, mis. 7d (tidak bisa digabung --since/--until)
  --author PATTERN  Filter substring case-sensitive pada nama atau email author
  --path PATHSPEC   Filter hanya commit yang menyentuh path ini
  --no-merges       Kecualikan merge commit dari hasil
  --numstat         Hitung statistik baris ditambahkan/dihapus (opt-in)
  --top N           Jumlah author dan file teratas, 1..100 (default 5)
  --format FORMAT   Hanya "markdown" yang didukung untuk report (default "markdown")
  --color WHEN      Kebijakan warna ANSI: auto, always, atau never (default "auto")
  --plain           Paksa output tanpa warna dan karakter Unicode
  --ascii           Paksa output hanya karakter ASCII
  --output PATH     Path file laporan di luar repository target (default "./gitveyra-report.md")
  --force           Izinkan menimpa file regular yang sudah ada

Contoh:
  gitveyra report --repo . --last 7d --output ../gitveyra-report.md
  gitveyra report --repo . --since 2026-01-01 --until 2026-01-31 --output ../gitveyra-report.md --force
`)
	}
}
