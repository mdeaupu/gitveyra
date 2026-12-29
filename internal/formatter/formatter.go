package formatter

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	pathpkg "path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mdeaupu/gitveyra/internal/models"
)

// Format adalah format output yang didukung formatter.
type Format string

const (
	FormatTable    Format = "table"
	FormatJSON     Format = "json"
	FormatMarkdown Format = "markdown"
)

// ColorMode adalah kebijakan warna yang diminta pengguna.
type ColorMode string

const (
	ColorAuto   ColorMode = "auto"
	ColorAlways ColorMode = "always"
	ColorNever  ColorMode = "never"
)

// RenderOptions mengatur format dan tampilan output formatter.
type RenderOptions struct {
	Format   Format
	Color    ColorMode
	Plain    bool
	ASCII    bool
	UseColor bool
}

const (
	SchemaVersion = "1.0"
	CLIVersion    = "1.0.0"

	mergePolicyNote = "Kebijakan merge: merge commit dihitung dalam total commit dan aktivitas author, tetapi dikecualikan dari frekuensi perubahan file; perubahan yang hanya muncul saat resolusi konflik merge tidak terhitung dalam frekuensi file."
	statsNote       = "Catatan: statistik aktivitas (commit, author, file) adalah indikator aktivitas metadata, bukan ukuran kualitas kode, produktivitas, atau kontribusi individual developer. GitVeyra tidak membaca isi file untuk analisis dan tidak melakukan code review atau security scanning."

	maxRecentCommits = 10
	pathColumnWidth  = 48
	barWidth         = 20
)

// Kode SGR ANSI manual; tidak pernah aktif untuk JSON/Markdown.
const (
	ansiReset   = "\x1b[0m"
	ansiBold    = "\x1b[1m"
	ansiDim     = "\x1b[2m"
	ansiRed     = "\x1b[31m"
	ansiGreen   = "\x1b[32m"
	ansiYellow  = "\x1b[33m"
	ansiMagenta = "\x1b[35m"
	ansiCyan    = "\x1b[36m"
)

// ResolveColor menentukan apakah warna ANSI aktif dengan urutan prioritas:
// format json/markdown > plain > color never > color always > NO_COLOR >
// TERM=dumb > TTY.
func ResolveColor(opts RenderOptions, isTTY bool, noColorEnv string, termEnv string) bool {
	if opts.Format == FormatJSON || opts.Format == FormatMarkdown {
		return false
	}
	if opts.Plain {
		return false
	}
	switch opts.Color {
	case ColorNever:
		return false
	case ColorAlways:
		return true
	}
	if noColorEnv != "" {
		return false
	}
	if termEnv == "dumb" {
		return false
	}
	return isTTY
}

// Summary menulis ringkasan terminal dari ActivitySummary tanpa ANSI color.
func Summary(w io.Writer, s models.ActivitySummary) error {
	return SummaryWithOptions(w, s, RenderOptions{Format: FormatTable})
}

// Activity menulis rincian terminal dari ActivitySummary tanpa ANSI color.
func Activity(w io.Writer, s models.ActivitySummary) error {
	return ActivityWithOptions(w, s, RenderOptions{Format: FormatTable})
}

// Markdown menulis laporan Markdown lengkap dari ActivitySummary.
func Markdown(w io.Writer, s models.ActivitySummary) error {
	return MarkdownWithOptions(w, s, RenderOptions{Format: FormatMarkdown})
}

// SummaryWithOptions merender ringkasan sesuai format yang diminta.
func SummaryWithOptions(w io.Writer, s models.ActivitySummary, opts RenderOptions) error {
	return dispatch(w, s, opts, false)
}

// ActivityWithOptions merender aktivitas sesuai format yang diminta.
func ActivityWithOptions(w io.Writer, s models.ActivitySummary, opts RenderOptions) error {
	return dispatch(w, s, opts, true)
}

// MarkdownWithOptions merender laporan Markdown, atau JSON bila diminta.
func MarkdownWithOptions(w io.Writer, s models.ActivitySummary, opts RenderOptions) error {
	if opts.Format == FormatJSON {
		return RenderJSON(w, s, opts)
	}
	return writeMarkdown(w, s)
}

func dispatch(w io.Writer, s models.ActivitySummary, opts RenderOptions, detailed bool) error {
	switch opts.Format {
	case FormatJSON:
		return RenderJSON(w, s, opts)
	case FormatMarkdown:
		return MarkdownWithOptions(w, s, opts)
	default:
		if detailed {
			return writeActivityTable(w, s, opts)
		}
		return writeSummaryTable(w, s, opts)
	}
}

func effectiveColor(opts RenderOptions) bool {
	if opts.Format == FormatJSON || opts.Format == FormatMarkdown || opts.Plain || opts.Color == ColorNever {
		return false
	}
	return opts.UseColor
}

func effectiveASCII(opts RenderOptions) bool {
	return opts.ASCII || opts.Plain
}

func paint(useColor bool, code, text string) string {
	if !useColor || text == "" || code == "" {
		return text
	}
	return code + text + ansiReset
}

func coloredStatus(s models.ActivitySummary, useColor bool) string {
	label := statusLabel(s)
	switch label {
	case "[OK]":
		return paint(useColor, ansiGreen, label)
	case "[WARN]":
		return paint(useColor, ansiYellow, label)
	default:
		return paint(useColor, ansiCyan, label)
	}
}

func coloredBranch(s models.ActivitySummary, useColor bool) string {
	return paint(useColor, ansiCyan, branchLabel(s.Repo))
}

func coloredWorkingTree(s models.ActivitySummary, useColor bool) string {
	text := workingTreeDetailed(s.Repo)
	if strings.HasPrefix(workingTreeLabel(s.Repo), "clean") {
		return paint(useColor, ansiGreen, text)
	}
	return paint(useColor, ansiYellow, text)
}

func coloredLineStats(added, deleted int, useColor bool) string {
	add := paint(useColor, ansiGreen, fmt.Sprintf("+%d", added))
	del := paint(useColor, ansiRed, fmt.Sprintf("-%d", deleted))
	return add + " / " + del
}

func coloredCommitSummaryLine(c models.CommitSummary, numstat, useColor bool) string {
	hash := sanitize(c.ShortHash)
	if hash == "" {
		hash = shortHash(c.Hash)
	}
	var parts []string
	parts = append(parts, paint(useColor, ansiYellow, hash))
	if c.IsMerge {
		parts = append(parts, paint(useColor, ansiMagenta, "[merge]"))
	}
	parts = append(parts, paint(useColor, ansiDim, formatTimeOffset(c.Date)))
	author := sanitize(c.Author)
	if c.Email != "" {
		author += " <" + sanitize(c.Email) + ">"
	}
	parts = append(parts, author)
	parts = append(parts, sanitize(c.Subject))
	if numstat {
		stats := "(" + paint(useColor, ansiGreen, fmt.Sprintf("+%d", c.LinesAdded)) +
			"/" + paint(useColor, ansiRed, fmt.Sprintf("-%d", c.LinesDeleted)) + ")"
		parts = append(parts, stats)
	}
	return strings.Join(parts, "  ")
}

func ruleLine(ascii bool, width int) string {
	char := "─"
	if ascii {
		char = "-"
	}
	return strings.Repeat(char, width)
}

func ellipsisFor(ascii bool) string {
	if ascii {
		return "..."
	}
	return "…"
}

func writeSummaryTable(w io.Writer, s models.ActivitySummary, opts RenderOptions) error {
	useColor := effectiveColor(opts)
	ascii := effectiveASCII(opts)
	ell := ellipsisFor(ascii)

	var b strings.Builder
	fmt.Fprintf(&b, "%s %s\n", coloredStatus(s, useColor), paint(useColor, ansiBold, "Ringkasan Repository GitVeyra"))
	b.WriteString(ruleLine(ascii, 60) + "\n")
	fmt.Fprintf(&b, "Repository    : %s\n", sanitize(s.Repo.Path))
	fmt.Fprintf(&b, "Branch        : %s\n", coloredBranch(s, useColor))
	fmt.Fprintf(&b, "Working tree  : %s\n", coloredWorkingTree(s, useColor))
	fmt.Fprintf(&b, "Periode input : %s\n", filterInputsLabel(s))
	fmt.Fprintf(&b, "Rentang       : %s\n", resolvedRangeLabel(s))
	fmt.Fprintf(&b, "Filter aktif  : %s\n", activeFiltersLabel(s))
	fmt.Fprintf(&b, "Total commit  : %d\n", s.TotalCommits)
	if s.NumStat {
		fmt.Fprintf(&b, "Total baris   : %s\n", coloredLineStats(s.LinesAdded, s.LinesDeleted, useColor))
	}
	fmt.Fprintf(&b, "Author        : %d author\n", len(s.Authors))

	b.WriteString(paint(useColor, ansiBold, "File teratas  :") + "\n")
	if len(s.TopFiles) == 0 {
		b.WriteString("  (tidak ada perubahan file dalam filter)\n")
	} else {
		for _, f := range s.TopFiles {
			p := truncatePathWith(sanitize(f.Path), pathColumnWidth, ell)
			fmt.Fprintf(&b, "  - %s (%d perubahan)\n", p, f.ChangeCount)
		}
	}

	b.WriteString(paint(useColor, ansiBold, "Commit terbaru:") + "\n")
	if c := latestSummary(s); c != nil {
		fmt.Fprintf(&b, "  %s\n", coloredCommitSummaryLine(*c, s.NumStat, useColor))
	} else {
		b.WriteString("  (tidak ada commit)\n")
	}

	if note := emptyStateNote(s); note != "" {
		fmt.Fprintf(&b, "\n[INFO] %s\n", note)
	}
	fmt.Fprintf(&b, "\n[INFO] %s\n", mergePolicyNote)
	fmt.Fprintf(&b, "[INFO] %s\n", statsNote)
	fmt.Fprintf(&b, "%s\n", paint(useColor, ansiDim, fmt.Sprintf("Hint: jalankan 'gitveyra activity --repo %s' untuk rincian, atau 'gitveyra report --repo %s' untuk laporan Markdown.",
		sanitize(s.Repo.Path), sanitize(s.Repo.Path))))

	_, err := io.WriteString(w, b.String())
	return err
}

func writeActivityTable(w io.Writer, s models.ActivitySummary, opts RenderOptions) error {
	useColor := effectiveColor(opts)
	ascii := effectiveASCII(opts)
	ell := ellipsisFor(ascii)

	var b strings.Builder
	fmt.Fprintf(&b, "%s %s\n", coloredStatus(s, useColor), paint(useColor, ansiBold, "Aktivitas Repository GitVeyra"))
	b.WriteString(ruleLine(ascii, 60) + "\n")
	fmt.Fprintf(&b, "Repository    : %s\n", sanitize(s.Repo.Path))
	fmt.Fprintf(&b, "Branch        : %s\n", coloredBranch(s, useColor))
	fmt.Fprintf(&b, "Working tree  : %s\n", coloredWorkingTree(s, useColor))
	fmt.Fprintf(&b, "Periode input : %s\n", filterInputsLabel(s))
	fmt.Fprintf(&b, "Rentang       : %s\n", resolvedRangeLabel(s))
	fmt.Fprintf(&b, "Filter aktif  : %s\n", activeFiltersLabel(s))
	fmt.Fprintf(&b, "Total commit  : %d\n", s.TotalCommits)
	if s.NumStat {
		fmt.Fprintf(&b, "Total baris   : %s\n", coloredLineStats(s.LinesAdded, s.LinesDeleted, useColor))
	}
	b.WriteString("\n")

	fmt.Fprintf(&b, "%s (%d):\n", paint(useColor, ansiBold, "Author"), len(s.Authors))
	if len(s.Authors) == 0 {
		b.WriteString("  (tidak ada author dalam filter)\n")
	} else {
		for i, a := range s.Authors {
			fmt.Fprintf(&b, "  %d. %s <%s> - %d commit\n",
				i+1, sanitize(a.Name), sanitize(a.Email), a.CommitCount)
		}
	}
	b.WriteString("\n")

	fmt.Fprintf(&b, "%s (%d):\n", paint(useColor, ansiBold, "File sering berubah"), len(s.TopFiles))
	if len(s.TopFiles) == 0 {
		b.WriteString("  (tidak ada perubahan file dalam filter)\n")
	} else {
		for i, f := range s.TopFiles {
			p := truncatePathWith(sanitize(f.Path), pathColumnWidth, ell)
			fmt.Fprintf(&b, "  %d. %s - %d perubahan\n", i+1, p, f.ChangeCount)
		}
	}
	b.WriteString("\n")

	fmt.Fprintf(&b, "%s (%d):\n", paint(useColor, ansiBold, "Distribusi ekstensi"), len(s.ExtensionDistribution))
	if len(s.ExtensionDistribution) == 0 {
		b.WriteString("  (tidak ada data ekstensi dalam filter)\n")
	} else {
		rows := make([][]string, 0, len(s.ExtensionDistribution))
		for _, ext := range s.ExtensionDistribution {
			rows = append(rows, []string{
				sanitize(ext.Extension),
				fmt.Sprintf("%d", ext.FileCount),
				fmt.Sprintf("%d", ext.CommitCount),
			})
		}
		b.WriteString(indentLines(alignedTable(
			[]string{"Ekstensi", "File", "Commit"},
			rows,
			map[int]bool{1: true, 2: true},
		), "  "))
	}
	b.WriteString("\n")

	writeTimelineTable(&b, s.Timeline, ascii, ell, useColor)
	b.WriteString("\n")

	b.WriteString(paint(useColor, ansiBold, "Commit terbaru:") + "\n")
	recent := recentCommits(s)
	if len(recent) == 0 {
		b.WriteString("  (tidak ada commit)\n")
	} else {
		for i, c := range recent {
			fmt.Fprintf(&b, "  %d. %s\n", i+1, coloredCommitSummaryLine(c, s.NumStat, useColor))
		}
	}
	if c := latestSummary(s); c != nil && len(recent) > 0 {
		b.WriteString("\n  Detail commit terbaru:\n")
		fmt.Fprintf(&b, "  Hash    : %s\n", sanitize(c.Hash))
		fmt.Fprintf(&b, "  Author  : %s <%s>\n", sanitize(c.Author), sanitize(c.Email))
		fmt.Fprintf(&b, "  Tanggal : %s\n", paint(useColor, ansiDim, formatTimeOffset(c.Date)))
		fmt.Fprintf(&b, "  Merge   : %s\n", yesNo(c.IsMerge))
		fmt.Fprintf(&b, "  Subjek  : %s\n", sanitize(c.Subject))
	}
	b.WriteString("\n")

	fmt.Fprintf(&b, "Perubahan working tree (%d):\n", len(s.Repo.Changes))
	if len(s.Repo.Changes) == 0 {
		b.WriteString("  (clean, tidak ada perubahan)\n")
	} else {
		for _, change := range s.Repo.Changes {
			fmt.Fprintf(&b, "  %s\n", sanitize(change))
		}
	}

	if note := emptyStateNote(s); note != "" {
		fmt.Fprintf(&b, "\n[INFO] %s\n", note)
	}
	fmt.Fprintf(&b, "\n[INFO] %s\n", mergePolicyNote)
	fmt.Fprintf(&b, "[INFO] %s\n", statsNote)

	_, err := io.WriteString(w, b.String())
	return err
}

func writeTimelineTable(b *strings.Builder, tl models.ActivityTimeline, ascii bool, ell string, useColor bool) {
	granularity := sanitize(string(tl.Granularity))
	if granularity == "" {
		granularity = "(tidak tersedia)"
	}
	fmt.Fprintf(b, "Timeline (granularitas %s, %d bucket):\n", granularity, len(tl.Buckets))
	if len(tl.Buckets) == 0 {
		b.WriteString("  (tidak ada bucket timeline dalam filter)\n")
		return
	}
	maxCount := 0
	for _, bucket := range tl.Buckets {
		if bucket.CommitCount > maxCount {
			maxCount = bucket.CommitCount
		}
	}
	rows := make([][]string, 0, len(tl.Buckets))
	for _, bucket := range tl.Buckets {
		period := truncatePathWith(sanitize(bucket.Period), 24, ell)
		rows = append(rows, []string{
			period,
			fmt.Sprintf("%d", bucket.CommitCount),
			coloredBarFor(bucket.CommitCount, maxCount, barWidth, ascii, useColor),
		})
	}
	b.WriteString(indentLines(alignedTable(
		[]string{"Periode", "Commit", "Grafik"},
		rows,
		map[int]bool{1: true},
	), "  "))
}

func writeMarkdown(w io.Writer, s models.ActivitySummary) error {
	var b strings.Builder

	b.WriteString("# Laporan Aktivitas Repository GitVeyra\n\n")

	b.WriteString("## Ringkasan Repository\n\n")
	b.WriteString("| Item | Nilai |\n")
	b.WriteString("| --- | --- |\n")
	fmt.Fprintf(&b, "| Path repository | %s |\n", mdCell(s.Repo.Path))
	fmt.Fprintf(&b, "| Branch | %s |\n", mdCell(branchLabel(s.Repo)))
	fmt.Fprintf(&b, "| Working tree | %s |\n", mdCell(workingTreeLabel(s.Repo)))
	fmt.Fprintf(&b, "| Total commit | %d |\n", s.TotalCommits)
	fmt.Fprintf(&b, "| Jumlah author (Top-N) | %d |\n", len(s.Authors))
	fmt.Fprintf(&b, "| File unik (Top-N) | %d |\n", len(s.TopFiles))
	if s.NumStat {
		fmt.Fprintf(&b, "| Baris ditambahkan | +%d |\n", s.LinesAdded)
		fmt.Fprintf(&b, "| Baris dihapus | -%d |\n", s.LinesDeleted)
	}
	fmt.Fprintf(&b, "| Waktu pembuatan | %s |\n", mdCell(generatedAtLabel(s.GeneratedAt)))
	b.WriteString("\n")

	b.WriteString("## Periode Analisis\n\n")
	fmt.Fprintf(&b, "- Input `--since`: %s\n", codeOrNone(s.SinceInput))
	fmt.Fprintf(&b, "- Input `--until`: %s\n", codeOrNone(s.UntilInput))
	if s.LastInput != "" {
		fmt.Fprintf(&b, "- Input `--last`: %s\n", codeOrNone(s.LastInput))
	}
	fmt.Fprintf(&b, "- Batas bawah (inklusif): %s\n", resolvedBoundLabel(s.Since, "bawah"))
	fmt.Fprintf(&b, "- Batas atas (eksklusif): %s\n", resolvedBoundLabel(s.Until, "atas"))
	fmt.Fprintf(&b, "- Filter aktif: %s\n", mdCell(activeFiltersLabel(s)))
	b.WriteString("\n")

	b.WriteString("## Kebijakan Perhitungan\n\n")
	fmt.Fprintf(&b, "- %s\n", mergePolicyNote)
	b.WriteString("- Rename dideteksi tanpa membandingkan isi blob (rename detection dinonaktifkan); rename dilaporkan sebagai path lama (D) dan path baru (A).\n")
	b.WriteString("- Author dikelompokkan berdasarkan pasangan persis nama dan email dari metadata Git tanpa normalisasi atau penggabungan otomatis.\n")
	b.WriteString("- Rentang filter bersifat setengah terbuka `[since, until)`: `since` inklusif dan `until` eksklusif, memakai author date dari commit.\n")
	b.WriteString("\n")

	b.WriteString("## Author\n\n")
	if len(s.Authors) == 0 {
		b.WriteString("(tidak ada author dalam filter)\n")
	} else {
		b.WriteString("| # | Nama | Email | Commit |\n")
		b.WriteString("| --- | --- | --- | --- |\n")
		for i, a := range s.Authors {
			fmt.Fprintf(&b, "| %d | %s | %s | %d |\n",
				i+1, mdCell(a.Name), mdCell(a.Email), a.CommitCount)
		}
	}
	b.WriteString("\n")

	b.WriteString("## File Sering Berubah\n\n")
	if len(s.TopFiles) == 0 {
		b.WriteString("(tidak ada perubahan file dalam filter)\n")
	} else {
		b.WriteString("| # | Path | Jumlah perubahan |\n")
		b.WriteString("| --- | --- | --- |\n")
		for i, f := range s.TopFiles {
			fmt.Fprintf(&b, "| %d | %s | %d |\n", i+1, mdCell(f.Path), f.ChangeCount)
		}
	}
	b.WriteString("\n")

	b.WriteString("## Distribusi Ekstensi\n\n")
	if len(s.ExtensionDistribution) == 0 {
		b.WriteString("(tidak ada data ekstensi dalam filter)\n")
	} else {
		b.WriteString("| # | Ekstensi | File unik | Commit |\n")
		b.WriteString("| --- | --- | --- | --- |\n")
		for i, ext := range s.ExtensionDistribution {
			fmt.Fprintf(&b, "| %d | %s | %d | %d |\n",
				i+1, mdCell(ext.Extension), ext.FileCount, ext.CommitCount)
		}
	}
	b.WriteString("\n")

	writeTimelineMarkdown(&b, s.Timeline)

	b.WriteString("## Commit Terbaru\n\n")
	recent := recentCommits(s)
	if len(recent) == 0 {
		b.WriteString("(tidak ada commit dalam filter)\n")
	} else {
		b.WriteString("| # | Hash | Tanggal | Author | Merge | Subjek | File | Baris |\n")
		b.WriteString("| --- | --- | --- | --- | --- | --- | --- | --- |\n")
		for i, c := range recent {
			hash := sanitize(c.ShortHash)
			if hash == "" {
				hash = shortHash(c.Hash)
			}
			merge := "-"
			if c.IsMerge {
				merge = "[merge]"
			}
			lines := "-"
			if s.NumStat {
				lines = fmt.Sprintf("+%d/-%d", c.LinesAdded, c.LinesDeleted)
			}
			author := sanitize(c.Author)
			if c.Email != "" {
				author += " <" + sanitize(c.Email) + ">"
			}
			fmt.Fprintf(&b, "| %d | %s | %s | %s | %s | %s | %d | %s |\n",
				i+1,
				mdCell(hash),
				mdCell(formatTimeOffset(c.Date)),
				mdCell(author),
				mdCell(merge),
				mdCell(c.Subject),
				c.FileCount,
				mdCell(lines),
			)
		}
	}
	b.WriteString("\n")

	if s.LatestCommit != nil {
		c := *s.LatestCommit
		b.WriteString("### Detail Commit Terbaru\n\n")
		fmt.Fprintf(&b, "- Hash: `%s`\n", sanitize(c.Hash))
		fmt.Fprintf(&b, "- Author: %s <%s>\n", mdCell(c.Author), mdCell(c.Email))
		fmt.Fprintf(&b, "- Tanggal (author date): %s (UTC: %s)\n", formatTimeOffset(c.Date), formatTimeUTC(c.Date))
		fmt.Fprintf(&b, "- Merge commit: %s\n", yesNo(c.IsMerge))
		fmt.Fprintf(&b, "- Subjek: %s\n", mdCell(c.Subject))
		b.WriteString("\n")
	}

	b.WriteString("## Perubahan Working Tree\n\n")
	if len(s.Repo.Changes) == 0 {
		b.WriteString("Working tree clean (tidak ada perubahan).\n")
	} else {
		fmt.Fprintf(&b, "Terdeteksi %d perubahan (snapshot saat pemeriksaan):\n\n", len(s.Repo.Changes))
		for _, change := range s.Repo.Changes {
			fmt.Fprintf(&b, "- `%s`\n", sanitize(change))
		}
	}
	b.WriteString("\n")

	if note := emptyStateNote(s); note != "" {
		fmt.Fprintf(&b, "> [INFO] %s\n\n", note)
	}

	b.WriteString("## Batas Interpretasi Statistik\n\n")
	fmt.Fprintf(&b, "%s\n", statsNote)
	b.WriteString("\nGitVeyra hanya membaca metadata dan riwayat Git lokal secara read-only, tidak mengirim data ke layanan eksternal, dan tidak menilai kualitas kode maupun produktivitas developer.\n")

	_, err := io.WriteString(w, b.String())
	return err
}

func writeTimelineMarkdown(b *strings.Builder, tl models.ActivityTimeline) {
	b.WriteString("## Timeline Aktivitas\n\n")
	granularity := sanitize(string(tl.Granularity))
	if granularity == "" {
		granularity = "(tidak tersedia)"
	}
	fmt.Fprintf(b, "Granularitas: `%s` (%d bucket).\n\n", strings.ReplaceAll(granularity, "`", "'"), len(tl.Buckets))
	if len(tl.Buckets) == 0 {
		b.WriteString("(tidak ada bucket timeline dalam filter)\n\n")
		return
	}
	maxCount := 0
	for _, bucket := range tl.Buckets {
		if bucket.CommitCount > maxCount {
			maxCount = bucket.CommitCount
		}
	}
	rows := make([][]string, 0, len(tl.Buckets))
	for _, bucket := range tl.Buckets {
		rows = append(rows, []string{
			sanitize(bucket.Period),
			fmt.Sprintf("%d", bucket.CommitCount),
			barFor(bucket.CommitCount, maxCount, 24, true),
		})
	}
	b.WriteString("```text\n")
	b.WriteString(alignedTable([]string{"Periode", "Commit", "Grafik"}, rows, map[int]bool{1: true}))
	b.WriteString("```\n\n")
}

// RenderJSON menulis dokumen JSON deterministik tanpa ANSI.
func RenderJSON(w io.Writer, s models.ActivitySummary, _ RenderOptions) error {
	doc := jsonOutput{
		SchemaVersion: SchemaVersion,
		Version:       CLIVersion,
		Filters: jsonFilters{
			Since:    s.SinceInput,
			Until:    s.UntilInput,
			Last:     s.LastInput,
			Author:   s.AuthorFilter,
			Path:     s.PathFilter,
			NoMerges: s.NoMerges,
			NumStat:  s.NumStat,
		},
		Summary: normalizeForJSON(s),
	}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return err
	}
	_, err := io.WriteString(w, buf.String())
	return err
}

type jsonOutput struct {
	SchemaVersion string                 `json:"schema_version"`
	Version       string                 `json:"version"`
	Filters       jsonFilters            `json:"filters"`
	Summary       models.ActivitySummary `json:"summary"`
}

type jsonFilters struct {
	Since    string `json:"since"`
	Until    string `json:"until"`
	Last     string `json:"last"`
	Author   string `json:"author"`
	Path     string `json:"path"`
	NoMerges bool   `json:"no_merges"`
	NumStat  bool   `json:"numstat"`
}

// normalizeForJSON memastikan seluruh slice kosong menjadi [] (bukan null).
func normalizeForJSON(s models.ActivitySummary) models.ActivitySummary {
	if s.Repo.Changes == nil {
		s.Repo.Changes = []string{}
	}
	if s.Authors == nil {
		s.Authors = []models.AuthorActivity{}
	}
	if s.TopFiles == nil {
		s.TopFiles = []models.FileChangeFrequency{}
	}
	if s.ExtensionDistribution == nil {
		s.ExtensionDistribution = []models.ExtensionStat{}
	}
	if s.RecentCommits == nil {
		s.RecentCommits = []models.CommitSummary{}
	}
	if s.Timeline.Buckets == nil {
		s.Timeline.Buckets = []models.TimeBucket{}
	}
	if s.Timeline.ByHour == nil {
		s.Timeline.ByHour = []models.HourDist{}
	}
	if s.Timeline.ByDayOfWeek == nil {
		s.Timeline.ByDayOfWeek = []models.DayOfWeekDist{}
	}
	if s.LatestCommit != nil {
		latest := *s.LatestCommit
		if latest.Files == nil {
			latest.Files = []string{}
		}
		s.LatestCommit = &latest
	}
	return s
}

func latestSummary(s models.ActivitySummary) *models.CommitSummary {
	if s.LatestCommit != nil {
		c := *s.LatestCommit
		return &models.CommitSummary{
			Hash:         c.Hash,
			ShortHash:    shortHash(c.Hash),
			Author:       c.Author,
			Email:        c.Email,
			Date:         c.Date,
			Subject:      c.Subject,
			IsMerge:      c.IsMerge,
			FileCount:    len(c.Files),
			LinesAdded:   c.LinesAdded,
			LinesDeleted: c.LinesDeleted,
		}
	}
	if len(s.RecentCommits) > 0 {
		c := s.RecentCommits[0]
		return &c
	}
	return nil
}

func recentCommits(s models.ActivitySummary) []models.CommitSummary {
	list := s.RecentCommits
	if len(list) == 0 && s.LatestCommit != nil {
		c := *s.LatestCommit
		list = []models.CommitSummary{{
			Hash:         c.Hash,
			ShortHash:    shortHash(c.Hash),
			Author:       c.Author,
			Email:        c.Email,
			Date:         c.Date,
			Subject:      c.Subject,
			IsMerge:      c.IsMerge,
			FileCount:    len(c.Files),
			LinesAdded:   c.LinesAdded,
			LinesDeleted: c.LinesDeleted,
		}}
	}
	if len(list) > maxRecentCommits {
		list = list[:maxRecentCommits]
	}
	return list
}

func commitSummaryLine(c models.CommitSummary, numstat bool) string {
	hash := sanitize(c.ShortHash)
	if hash == "" {
		hash = shortHash(c.Hash)
	}
	var parts []string
	parts = append(parts, hash)
	if c.IsMerge {
		parts = append(parts, "[merge]")
	}
	parts = append(parts, formatTimeOffset(c.Date))
	author := sanitize(c.Author)
	if c.Email != "" {
		author += " <" + sanitize(c.Email) + ">"
	}
	parts = append(parts, author)
	parts = append(parts, sanitize(c.Subject))
	if numstat {
		parts = append(parts, fmt.Sprintf("(+%d/-%d)", c.LinesAdded, c.LinesDeleted))
	}
	return strings.Join(parts, "  ")
}

func barFor(count, max, width int, ascii bool) string {
	if width <= 0 {
		return ""
	}
	full, empty := "█", "░"
	if ascii {
		full, empty = "#", "."
	}
	filled := 0
	if max > 0 && count > 0 {
		filled = count * width / max
		if filled == 0 {
			filled = 1
		}
		if filled > width {
			filled = width
		}
	}
	return strings.Repeat(full, filled) + strings.Repeat(empty, width-filled)
}

// coloredBarFor memberi warna pada bar timeline: bagian terisi cyan, latar dim.
// Saat useColor=false, hasil sama persis dengan barFor.
func coloredBarFor(count, max, width int, ascii bool, useColor bool) string {
	if width <= 0 {
		return ""
	}
	full, empty := "█", "░"
	if ascii {
		full, empty = "#", "."
	}
	filled := 0
	if max > 0 && count > 0 {
		filled = count * width / max
		if filled == 0 {
			filled = 1
		}
		if filled > width {
			filled = width
		}
	}
	if !useColor {
		return strings.Repeat(full, filled) + strings.Repeat(empty, width-filled)
	}
	var b strings.Builder
	if filled > 0 {
		b.WriteString(paint(useColor, ansiCyan, strings.Repeat(full, filled)))
	}
	if width-filled > 0 {
		b.WriteString(paint(useColor, ansiDim, strings.Repeat(empty, width-filled)))
	}
	return b.String()
}

// truncatePath memotong path panjang dari tengah dengan mempertahankan ekstensi.
func truncatePath(p string, max int) string {
	return truncatePathWith(p, max, "…")
}

func truncatePathWith(p string, max int, ell string) string {
	if max <= 0 {
		return ""
	}
	r := []rune(p)
	if len(r) <= max {
		return p
	}
	ellRunes := []rune(ell)
	if max <= len(ellRunes) {
		return string(r[:max])
	}
	keep := max - len(ellRunes)
	head := keep / 2
	tail := keep - head
	extLen := len([]rune(pathpkg.Ext(p)))
	if extLen > tail && extLen <= keep {
		tail = extLen
		head = keep - tail
	}
	return string(r[:head]) + ell + string(r[len(r)-tail:])
}

// visibleWidth menghitung lebar tampilan sel dengan mengabaikan kode SGR ANSI
// agar perataan tabel tetap benar saat warna aktif.
func visibleWidth(s string) int {
	width := 0
	for i := 0; i < len(s); {
		if s[i] == '\x1b' && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && !((s[j] >= 'A' && s[j] <= 'Z') || (s[j] >= 'a' && s[j] <= 'z')) {
				j++
			}
			if j < len(s) {
				j++
			}
			i = j
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r != utf8.RuneError || size != 1 {
			width++
		}
		i += size
	}
	return width
}

func alignedTable(headers []string, rows [][]string, rightAlign map[int]bool) string {
	widths := make([]int, len(headers))
	for i, h := range headers {
		widths[i] = visibleWidth(h)
	}
	for _, row := range rows {
		for i, cell := range row {
			if i < len(widths) {
				if n := visibleWidth(cell); n > widths[i] {
					widths[i] = n
				}
			}
		}
	}
	var b strings.Builder
	writeLine := func(cells []string) {
		for i, cell := range cells {
			if i >= len(widths) {
				continue
			}
			pad := widths[i] - visibleWidth(cell)
			if pad < 0 {
				pad = 0
			}
			if rightAlign[i] {
				b.WriteString(strings.Repeat(" ", pad))
				b.WriteString(cell)
			} else {
				b.WriteString(cell)
				b.WriteString(strings.Repeat(" ", pad))
			}
			if i < len(cells)-1 {
				b.WriteString("  ")
			}
		}
		b.WriteString("\n")
	}
	writeLine(headers)
	for _, row := range rows {
		writeLine(row)
	}
	return b.String()
}

func indentLines(s, prefix string) string {
	lines := strings.Split(s, "\n")
	var b strings.Builder
	for _, line := range lines {
		if line == "" {
			continue
		}
		b.WriteString(prefix)
		b.WriteString(line)
		b.WriteString("\n")
	}
	return b.String()
}

func statusLabel(s models.ActivitySummary) string {
	if s.TotalCommits == 0 {
		return "[INFO]"
	}
	if s.Repo.IsDirty || len(s.Repo.Changes) > 0 {
		return "[WARN]"
	}
	return "[OK]"
}

func emptyStateNote(s models.ActivitySummary) string {
	if s.TotalCommits > 0 {
		return ""
	}
	if s.Repo.Unborn || s.Repo.HeadOID == "" {
		return "Repository belum memiliki commit (unborn HEAD); belum ada aktivitas yang dapat diringkas."
	}
	if s.SinceInput != "" || s.UntilInput != "" || s.LastInput != "" || s.Since != nil || s.Until != nil {
		return "Tidak ada commit dalam rentang filter yang dipilih."
	}
	return "Tidak ada commit yang dapat diringkas."
}

func branchLabel(repo models.RepoInfo) string {
	name := sanitize(repo.Branch)
	switch {
	case repo.Unborn:
		if name == "" {
			return "(unborn)"
		}
		return name + " (unborn)"
	case repo.Detached:
		if repo.HeadOID != "" {
			return "(detached @ " + shortHash(repo.HeadOID) + ")"
		}
		return "(detached)"
	case name == "":
		return "(tidak diketahui)"
	default:
		return name
	}
}

func shortHash(hash string) string {
	if len(hash) > 7 {
		return sanitize(hash[:7])
	}
	return sanitize(hash)
}

func workingTreeLabel(repo models.RepoInfo) string {
	if !repo.IsDirty && len(repo.Changes) == 0 {
		return "clean"
	}
	if len(repo.Changes) == 0 {
		return "dirty"
	}
	return fmt.Sprintf("dirty (%d perubahan)", len(repo.Changes))
}

func workingTreeDetailed(repo models.RepoInfo) string {
	label := workingTreeLabel(repo)
	if len(repo.Changes) == 0 {
		return label
	}
	staged, unstaged, untracked := classifyChanges(repo.Changes)
	return fmt.Sprintf("%s [staged %d, unstaged %d, untracked %d]", label, staged, unstaged, untracked)
}

// classifyChanges memberi rincian ringkas dari Repo.Changes. Status gabungan
// dari gitreader sudah kehilangan posisi X/Y, sehingga A/D dianggap staged,
// M dianggap unstaged, dan status dua karakter dihitung keduanya.
func classifyChanges(changes []string) (staged, unstaged, untracked int) {
	for _, change := range changes {
		status := change
		if i := strings.IndexByte(change, ' '); i >= 0 {
			status = change[:i]
		}
		switch {
		case status == "??" || status == "?" || status == "!!" || status == "!":
			untracked++
		case len(status) >= 2:
			staged++
			unstaged++
		case status == "A" || status == "D":
			staged++
		default:
			unstaged++
		}
	}
	return staged, unstaged, untracked
}

func filterInputsLabel(s models.ActivitySummary) string {
	since := sanitize(s.SinceInput)
	if since == "" {
		since = "(tidak diisi)"
	}
	until := sanitize(s.UntilInput)
	if until == "" {
		until = "(tidak diisi)"
	}
	out := fmt.Sprintf("--since %s, --until %s", since, until)
	if s.LastInput != "" {
		out += ", --last " + sanitize(s.LastInput)
	}
	return out
}

func activeFiltersLabel(s models.ActivitySummary) string {
	var parts []string
	if s.SinceInput != "" {
		parts = append(parts, "--since "+sanitize(s.SinceInput))
	}
	if s.UntilInput != "" {
		parts = append(parts, "--until "+sanitize(s.UntilInput))
	}
	if s.LastInput != "" {
		parts = append(parts, "--last "+sanitize(s.LastInput))
	}
	if s.AuthorFilter != "" {
		parts = append(parts, "--author "+sanitize(s.AuthorFilter))
	}
	if s.PathFilter != "" {
		parts = append(parts, "--path "+sanitize(s.PathFilter))
	}
	if s.NoMerges {
		parts = append(parts, "--no-merges")
	}
	if s.NumStat {
		parts = append(parts, "--numstat")
	}
	if len(parts) == 0 {
		return "(tidak ada filter aktif)"
	}
	return strings.Join(parts, ", ")
}

func resolvedRangeLabel(s models.ActivitySummary) string {
	lower := "(tanpa batas bawah)"
	if s.Since != nil {
		lower = formatTimeOffset(*s.Since)
	}
	upper := "(tanpa batas atas)"
	if s.Until != nil {
		upper = formatTimeOffset(*s.Until)
	}
	return fmt.Sprintf("[%s, %s) (until eksklusif)", lower, upper)
}

func resolvedBoundLabel(t *time.Time, which string) string {
	if t == nil {
		return "(tidak ada batas " + which + ")"
	}
	return fmt.Sprintf("%s (UTC: %s)", formatTimeOffset(*t), formatTimeUTC(*t))
}

func generatedAtLabel(t time.Time) string {
	if t.IsZero() {
		return "(tidak tersedia)"
	}
	return fmt.Sprintf("%s (UTC: %s)", formatTimeOffset(t), formatTimeUTC(t))
}

func formatTimeOffset(t time.Time) string {
	return t.Format("2006-01-02 15:04:05 -07:00")
}

func formatTimeUTC(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04:05 UTC")
}

func yesNo(v bool) string {
	if v {
		return "ya"
	}
	return "tidak"
}

func codeOrNone(input string) string {
	if input == "" {
		return "(tidak diisi)"
	}
	return "`" + strings.ReplaceAll(sanitize(input), "`", "'") + "`"
}

// sanitize menetralkan karakter kontrol (termasuk ESC/ANSI) menjadi bentuk
// escape teks yang aman ditampilkan di terminal maupun Markdown.
func sanitize(input string) string {
	if input == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(input))
	for _, r := range input {
		switch r {
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if unicode.IsControl(r) {
				if r <= 0xff {
					fmt.Fprintf(&b, `\x%02x`, r)
				} else {
					fmt.Fprintf(&b, `\u%04x`, r)
				}
				continue
			}
			b.WriteRune(r)
		}
	}
	return b.String()
}

func mdCell(input string) string {
	return strings.ReplaceAll(sanitize(input), "|", `\|`)
}
