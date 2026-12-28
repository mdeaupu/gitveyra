package formatter

import (
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"

	"github.com/mdeaupu/gitveyra/internal/models"
)

const (
	mergePolicyNote = "Kebijakan merge: merge commit dihitung dalam total commit dan aktivitas author, tetapi dikecualikan dari frekuensi perubahan file; perubahan yang hanya muncul saat resolusi konflik merge tidak terhitung dalam frekuensi file."
	statsNote       = "Catatan: statistik aktivitas (commit, author, file) adalah indikator aktivitas metadata, bukan ukuran kualitas kode, produktivitas, atau kontribusi individual developer (BR-GV-12). MVP tidak membaca isi file untuk analisis dan tidak melakukan code review atau security scanning (BR-GV-14)."
)

// Summary menulis ringkasan terminal dari ActivitySummary tanpa ANSI color.
func Summary(w io.Writer, s models.ActivitySummary) error {
	var b strings.Builder

	status := statusLabel(s)
	fmt.Fprintf(&b, "%s Ringkasan Repository GitVeyra\n", status)
	fmt.Fprintf(&b, "Repository    : %s\n", sanitize(s.Repo.Path))
	fmt.Fprintf(&b, "Branch        : %s\n", branchLabel(s.Repo))
	fmt.Fprintf(&b, "Working tree  : %s\n", workingTreeLabel(s.Repo))
	fmt.Fprintf(&b, "Periode input : %s\n", filterInputsLabel(s))
	fmt.Fprintf(&b, "Rentang       : %s\n", resolvedRangeLabel(s))
	fmt.Fprintf(&b, "Total commit  : %d\n", s.TotalCommits)
	fmt.Fprintf(&b, "Author        : %d author\n", len(s.Authors))
	b.WriteString("File teratas  :\n")
	if len(s.TopFiles) == 0 {
		b.WriteString("  (tidak ada perubahan file dalam filter)\n")
	} else {
		for _, f := range s.TopFiles {
			fmt.Fprintf(&b, "  - %s (%d perubahan)\n", sanitize(f.Path), f.ChangeCount)
		}
	}
	b.WriteString("Commit terbaru:\n")
	if s.LatestCommit == nil {
		b.WriteString("  (tidak ada commit)\n")
	} else {
		fmt.Fprintf(&b, "  %s\n", latestCommitLine(*s.LatestCommit))
	}

	if note := emptyStateNote(s); note != "" {
		fmt.Fprintf(&b, "[INFO] %s\n", note)
	}
	fmt.Fprintf(&b, "[INFO] %s\n", mergePolicyNote)
	fmt.Fprintf(&b, "[INFO] %s\n", statsNote)

	_, err := io.WriteString(w, b.String())
	return err
}

// Activity menulis rincian terminal dari ActivitySummary tanpa ANSI color.
func Activity(w io.Writer, s models.ActivitySummary) error {
	var b strings.Builder

	status := statusLabel(s)
	fmt.Fprintf(&b, "%s Aktivitas Repository GitVeyra\n", status)
	fmt.Fprintf(&b, "Repository    : %s\n", sanitize(s.Repo.Path))
	fmt.Fprintf(&b, "Branch        : %s\n", branchLabel(s.Repo))
	fmt.Fprintf(&b, "Working tree  : %s\n", workingTreeLabel(s.Repo))
	fmt.Fprintf(&b, "Periode input : %s\n", filterInputsLabel(s))
	fmt.Fprintf(&b, "Rentang       : %s\n", resolvedRangeLabel(s))
	fmt.Fprintf(&b, "Total commit  : %d\n", s.TotalCommits)
	b.WriteString("\n")

	fmt.Fprintf(&b, "Author (%d):\n", len(s.Authors))
	if len(s.Authors) == 0 {
		b.WriteString("  (tidak ada author dalam filter)\n")
	} else {
		for i, a := range s.Authors {
			fmt.Fprintf(&b, "  %d. %s <%s> - %d commit\n",
				i+1, sanitize(a.Name), sanitize(a.Email), a.CommitCount)
		}
	}
	b.WriteString("\n")

	fmt.Fprintf(&b, "File sering berubah (%d):\n", len(s.TopFiles))
	if len(s.TopFiles) == 0 {
		b.WriteString("  (tidak ada perubahan file dalam filter)\n")
	} else {
		for i, f := range s.TopFiles {
			fmt.Fprintf(&b, "  %d. %s - %d perubahan\n", i+1, sanitize(f.Path), f.ChangeCount)
		}
	}
	b.WriteString("\n")

	b.WriteString("Commit terbaru:\n")
	if s.LatestCommit == nil {
		b.WriteString("  (tidak ada commit)\n")
	} else {
		c := *s.LatestCommit
		fmt.Fprintf(&b, "  Hash    : %s\n", sanitize(c.Hash))
		fmt.Fprintf(&b, "  Author  : %s <%s>\n", sanitize(c.Author), sanitize(c.Email))
		fmt.Fprintf(&b, "  Tanggal : %s\n", formatTimeOffset(c.Date))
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

// Markdown menulis laporan Markdown lengkap dari ActivitySummary.
func Markdown(w io.Writer, s models.ActivitySummary) error {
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
	fmt.Fprintf(&b, "| Waktu pembuatan | %s |\n", mdCell(generatedAtLabel(s.GeneratedAt)))
	b.WriteString("\n")

	b.WriteString("## Periode Analisis\n\n")
	fmt.Fprintf(&b, "- Input `--since`: %s\n", codeOrNone(s.SinceInput))
	fmt.Fprintf(&b, "- Input `--until`: %s\n", codeOrNone(s.UntilInput))
	fmt.Fprintf(&b, "- Batas bawah (inklusif): %s\n", resolvedBoundLabel(s.Since, "bawah"))
	fmt.Fprintf(&b, "- Batas atas (eksklusif): %s\n", resolvedBoundLabel(s.Until, "atas"))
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

	b.WriteString("## Commit Terbaru\n\n")
	if s.LatestCommit == nil {
		b.WriteString("(tidak ada commit dalam filter)\n")
	} else {
		c := *s.LatestCommit
		fmt.Fprintf(&b, "- Hash: `%s`\n", sanitize(c.Hash))
		fmt.Fprintf(&b, "- Author: %s <%s>\n", mdInline(c.Author), mdInline(c.Email))
		fmt.Fprintf(&b, "- Tanggal (author date): %s (UTC: %s)\n", formatTimeOffset(c.Date), formatTimeUTC(c.Date))
		fmt.Fprintf(&b, "- Merge commit: %s\n", yesNo(c.IsMerge))
		fmt.Fprintf(&b, "- Subjek: %s\n", mdInline(c.Subject))
	}
	b.WriteString("\n")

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
	if s.SinceInput != "" || s.UntilInput != "" || s.Since != nil || s.Until != nil {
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

func filterInputsLabel(s models.ActivitySummary) string {
	since := sanitize(s.SinceInput)
	if since == "" {
		since = "(tidak diisi)"
	}
	until := sanitize(s.UntilInput)
	if until == "" {
		until = "(tidak diisi)"
	}
	return fmt.Sprintf("--since %s, --until %s", since, until)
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

func latestCommitLine(c models.CommitRecord) string {
	merge := ""
	if c.IsMerge {
		merge = " [merge]"
	}
	return fmt.Sprintf("%s%s %s %s <%s> - %s",
		shortHash(c.Hash), merge, formatTimeOffset(c.Date),
		sanitize(c.Author), sanitize(c.Email), sanitize(c.Subject))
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

func mdInline(input string) string {
	return mdCell(input)
}
