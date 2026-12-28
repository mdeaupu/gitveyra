# GitVeyra

GitVeyra adalah CLI ringkas dan read-only yang merangkum aktivitas repository Git lokal menjadi ringkasan terminal dan laporan Markdown. Dibangun dengan Go dan Git CLI (standard library saja, tanpa dependensi eksternal), cocok untuk portfolio developer tooling.

## Prinsip inti

- **Read-only:** Hanya membaca metadata dan riwayat Git. Repository target tidak dimodifikasi (tidak ada commit, push, reset, rebase, atau perubahan file).
- **Lokal tanpa jaringan:** Tidak ada SaaS, database, GitHub/GitLab API, telemetry, atau AI code review. Semua data diolah lokal dari `.git`.
- **Tidak membaca isi source:** Hanya metadata commit (hash, author, email, tanggal, subjek, file yang berubah). Tidak ada analisis isi file.
- **Tidak menilai kualitas:** Frekuensi commit/file adalah indikator metadata, bukan ukuran produktivitas atau kualitas kode.

## Prasyarat

| Alat | Versi |
|------|-------|
| Go | Sesuai `go.mod` (saat ini Go 1.27.5) |
| Git CLI | Minimal 2.31 (dibutuhkan `--path-format=absolute`) |

## Build

```powershell
go build -o bin/gitveyra.exe ./cmd/gitveyra
```

## Test

```powershell
go test ./...
go vet ./...
```

## Cara pakai

```powershell
gitveyra <command> [flags]
```

Command:
- `summary` — Ringkasan singkat repository (branch, status, total commit, file, commit terbaru)
- `activity` — Detail aktivitas: Top-N author, Top-N file, commit terbaru, perubahan working tree
- `report` — Laporan Markdown ke file output
- `help` — Bantuan umum

Flag umum:
- `--repo PATH` — Path direktori repository target (default: direktori saat ini)
- `--since DATE` — Batas bawah inklusif (`YYYY-MM-DD` atau RFC3339 dengan offset)
- `--until DATE` — Batas atas eksklusif (`YYYY-MM-DD` atau RFC3339 dengan offset)
- `--top N` — Jumlah author dan file teratas, 1..100 (default 5)
- `--output PATH` — Path file laporan Markdown (hanya `report`, default `./gitveyra-report.md`)
- `--force` — Izinkan menimpa file regular yang sudah ada (hanya `report`)

### Contoh

```powershell
.\bin\gitveyra.exe summary --repo . --since 2026-12-01 --until 2026-12-31 --top 5
.\bin\gitveyra.exe activity --repo . --top 10
.\bin\gitveyra.exe report --repo . --output ../gitveyra-report.md --force
```

### Contoh output asli

Berikut adalah output aktual dari menjalankan GitVeyra terhadap repository uji (3 commit, 2 author, dalam rentang `2026-12-01` s.d. `2026-12-31`):

**`summary`**

```text
[OK] Ringkasan Repository GitVeyra
Repository    : C:\Users\hpdq4\AppData\Local\Temp\gv-demo
Branch        : main
Working tree  : clean
Periode input : --since 2026-12-01, --until 2026-12-31
Rentang       : [2026-12-01 00:00:00 +07:00, 2027-01-01 00:00:00 +07:00) (until eksklusif)
Total commit  : 3
Author        : 2 author
File teratas  :
  - hello.txt (2 perubahan)
  - docs.md (1 perubahan)
Commit terbaru:
  9210022 2026-12-12 09:00:00 +07:00 Second Author <second@example.com> - add docs
[INFO] Kebijakan merge: merge commit dihitung dalam total commit dan aktivitas author, tetapi dikecualikan dari frekuensi perubahan file; perubahan yang hanya muncul saat resolusi konflik merge tidak terhitung dalam frekuensi file.
[INFO] Catatan: statistik aktivitas (commit, author, file) adalah indikator aktivitas metadata, bukan ukuran kualitas kode, produktivitas, atau kontribusi individual developer (BR-GV-12). MVP tidak membaca isi file untuk analisis dan tidak melakukan code review atau security scanning (BR-GV-14).
```

**`activity`**

```text
[OK] Aktivitas Repository GitVeyra
Repository    : C:\Users\hpdq4\AppData\Local\Temp\gv-demo
Branch        : main
Working tree  : clean
Periode input : --since 2026-12-01, --until 2026-12-31
Rentang       : [2026-12-01 00:00:00 +07:00, 2027-01-01 00:00:00 +07:00) (until eksklusif)
Total commit  : 3

Author (2):
  1. Demo Author <demo@example.com> - 2 commit
  2. Second Author <second@example.com> - 1 commit

File sering berubah (2):
  1. hello.txt - 2 perubahan
  2. docs.md - 1 perubahan

Commit terbaru:
  Hash    : 9210022935ee53b93d6ff2614c08da8415d1de4d
  Author  : Second Author <second@example.com>
  Tanggal : 2026-12-12 09:00:00 +07:00
  Merge   : tidak
  Subjek  : add docs

Perubahan working tree (0):
  (clean, tidak ada perubahan)
```

**`report` (Markdown)**

```markdown
# Laporan Aktivitas Repository GitVeyra

## Ringkasan Repository

| Item | Nilai |
| --- | --- |
| Path repository | C:\Users\hpdq4\AppData\Local\Temp\gv-demo |
| Branch | main |
| Working tree | clean |
| Total commit | 3 |
| Jumlah author (Top-N) | 2 |
| Waktu pembuatan | 2026-12-28 22:21:57 +07:00 (UTC: 2026-12-28 15:21:57 UTC) |

## Periode Analisis

- Input `--since`: `2026-12-01`
- Input `--until`: `2026-12-31`
- Batas bawah (inklusif): 2026-12-01 00:00:00 +07:00 (UTC: 2026-11-30 17:00:00 UTC)
- Batas atas (eksklusif): 2027-01-01 00:00:00 +07:00 (UTC: 2026-12-31 17:00:00 UTC)

## Kebijakan Perhitungan

- Kebijakan merge: merge commit dihitung dalam total commit dan aktivitas author, tetapi dikecualikan dari frekuensi perubahan file; perubahan yang hanya muncul saat resolusi konflik merge tidak terhitung dalam frekuensi file.
- Rename dideteksi tanpa membandingkan isi blob (rename detection dinonaktifkan); rename dilaporkan sebagai path lama (D) dan path baru (A).
- Author dikelompokkan berdasarkan pasangan persis nama dan email dari metadata Git tanpa normalisasi atau penggabungan otomatis.
- Rentang filter bersifat setengah terbuka `[since, until)`: `since` inklusif dan `until` eksklusif, memakai author date dari commit.

## Author

| # | Nama | Email | Commit |
| --- | --- | --- | --- |
| 1 | Demo Author | demo@example.com | 2 |
| 2 | Second Author | second@example.com | 1 |

## File Sering Berubah

| # | Path | Jumlah perubahan |
| --- | --- | --- |
| 1 | hello.txt | 2 |
| 2 | docs.md | 1 |

## Commit Terbaru

- Hash: `9210022935ee53b93d6ff2614c08da8415d1de4d`
- Author: Second Author <second@example.com>
- Tanggal (author date): 2026-12-12 09:00:00 +07:00 (UTC: 2026-12-12 02:00:00 UTC)
- Merge commit: tidak
- Subjek: add docs

## Perubahan Working Tree

Working tree clean (tidak ada perubahan).

## Batas Interpretasi Statistik

Catatan: statistik aktivitas (commit, author, file) adalah indikator aktivitas metadata, bukan ukuran kualitas kode, produktivitas, atau kontribusi individual developer (BR-GV-12). MVP tidak membaca isi file untuk analisis dan tidak melakukan code review atau security scanning (BR-GV-14).

GitVeyra hanya membaca metadata dan riwayat Git lokal secara read-only, tidak mengirim data ke layanan eksternal, dan tidak menilai kualitas kode maupun produktivitas developer.
```

## Struktur direktori

```
cmd/gitveyra/      # Titik masuk CLI (main.go)
internal/          # Paket inti
  analyzer/        # Filter tanggal, hitung, urutkan, Top-N, ActivitySummary
  cli/             # Parsing flag, orkestrasi, pemetaan exit code
  formatter/       # Rendering terminal dan Markdown
  gitreader/       # Eksekusi Git read-only dan parsing output NUL-delimited
  models/          # Model data internal (RepoInfo, CommitRecord, ActivitySummary, dst.)
  resolver/        # Validasi path dan resolusi root repository Git
  writer/          # Validasi lokasi output dan penulisan file Markdown
docs/              # PRD, Business Rules, Arsitektur, Tech Stack, Design System, Data Schema
```

## Exit code

| Kode | Arti |
|------|------|
| 0 | Berhasil (termasuk help, repository kosong, filter tanpa hasil) |
| 1 | Flag, argumen, nilai `--top`, atau tanggal/filter tidak valid |
| 2 | Repository tidak valid/bare, Git tidak tersedia/timeout/versi tidak didukung, command Git gagal, atau output malformed |
| 3 | Gagal menulis laporan (di dalam repo target, sudah ada tanpa `--force`, symlink/direktori, induk tidak ada, I/O gagal) |
| 4 | Error internal yang tidak terklasifikasi |

## Batasan MVP

- Statistik aktivitas (commit, author, file) adalah indikator metadata, **bukan** ukuran kualitas kode, produktivitas, atau kontribusi individual developer.
- Tidak ada penggabungan identitas author otomatis (nama dan email yang berbeda = identitas berbeda).
- Merge commit dihitung dalam total commit dan aktivitas author, tetapi **diekeslualikan** dari frekuensi perubahan file.
- Rename dilaporkan sebagai hapus (`D`) + tambah (`A`) tanpa membandingkan isi blob.
- Rentang waktu bersifat setengah terbuka `[since, until)`: `since` inklusif, `until` eksklusif.
- Laporan Markdown tidak ditimpa tanpa `--force`, dan tidak boleh berada di dalam repository target.

## Lisensi

Proyek portfolio. Lihat `AGENTS.md` untuk pedoman pengembangan dan `docs/BUSINESS_RULES.md` untuk kontrak normatif MVP.
