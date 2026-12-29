# GitVeyra

**GitVeyra** adalah command-line tool untuk memahami aktivitas repository Git lokal melalui ringkasan terminal dan laporan Markdown.

Dibangun menggunakan Go dan Git CLI tanpa dependensi eksternal, GitVeyra membantu developer melihat gambaran aktivitas repository mulai dari riwayat commit, kontributor, file yang sering berubah, hingga tren aktivitas langsung dari lingkungan lokal.

GitVeyra dirancang dengan tiga prinsip: **read-only, local-first, dan transparan**. Tool ini membaca metadata Git tanpa mengubah repository, mengirim data ke layanan eksternal, atau menilai kualitas kode.

## Daftar isi

- [GitVeyra](#gitveyra)
  - [Daftar isi](#daftar-isi)
  - [Prinsip desain](#prinsip-desain)
  - [Fitur utama](#fitur-utama)
  - [Prasyarat](#prasyarat)
  - [Build dan instalasi](#build-dan-instalasi)
    - [Menjalankan `gitveyra` langsung dari mana saja](#menjalankan-gitveyra-langsung-dari-mana-saja)
  - [Menjalankan pengujian](#menjalankan-pengujian)
  - [Penggunaan](#penggunaan)
    - [Flag umum](#flag-umum)
    - [Warna terminal dan deteksi TTY](#warna-terminal-dan-deteksi-tty)
  - [Contoh penggunaan](#contoh-penggunaan)
    - [Contoh output](#contoh-output)
  - [Exit code](#exit-code)
  - [Struktur proyek](#struktur-proyek)
  - [Keputusan teknis](#keputusan-teknis)
  - [Batasan dan interpretasi](#batasan-dan-interpretasi)
  - [Tentang proyek](#tentang-proyek)
  - [Lisensi](#lisensi)

## Prinsip desain

- **Read-only:** GitVeyra hanya membaca metadata dan riwayat Git. Tidak ada commit, push, reset, rebase, perubahan index, maupun perubahan file pada repository target.
- **Local-first:** Seluruh pemrosesan dilakukan secara lokal dari direktori `.git`. Tidak ada SaaS, database, GitHub/GitLab API, telemetry, maupun AI code review.
- **Berbasis metadata:** Analisis menggunakan metadata commit seperti hash, author, email, tanggal, subjek, parent, nama file, dan status perubahan. Ketika `--numstat` diaktifkan, Git menghitung statistik baris secara internal; GitVeyra hanya mengambil angka `added`/`deleted` beserta path. Isi source code tidak dibuka, disimpan, atau ditampilkan.
- **Bukan alat penilaian:** Jumlah commit, aktivitas author, perubahan file, dan statistik baris hanya menggambarkan aktivitas repository. Angka-angka tersebut bukan ukuran kualitas kode, produktivitas, atau kontribusi individual.

## Fitur utama

- **Beberapa tampilan analisis:** `summary` untuk ringkasan cepat, `activity` untuk rincian aktivitas, serta `report` untuk menghasilkan laporan Markdown. Tersedia juga command `version` dan `help`.
- **Filter fleksibel:** Saring riwayat berdasarkan rentang tanggal, periode relatif, author, path, atau kecualikan merge commit.
- **Statistik perubahan baris:** Gunakan `--numstat` secara opsional untuk melihat jumlah baris yang ditambahkan dan dihapus, dihitung secara internal oleh Git.
- **Gambaran pola aktivitas:** Lihat distribusi ekstensi file, timeline harian/mingguan/bulanan, dan hingga 10 commit terbaru.
- **Output sesuai kebutuhan:** Pilih format `table`, `json`, atau `markdown` untuk `summary` dan `activity`. Command `report` menghasilkan file Markdown.
- **Struktur JSON konsisten:** Menyertakan `schema_version: "1.0"`, informasi versi, metadata filter, dan array kosong sebagai `[]`.
- **Output terminal adaptif:** Mendukung pengaturan warna, mode ASCII, variabel `NO_COLOR`, `TERM=dumb`, dan deteksi TTY.

## Prasyarat

| Alat | Versi |
|------|-------|
| Go | Mengikuti versi yang ditetapkan di `go.mod` (saat ini Go 1.27.5) |
| Git CLI | 2.31 atau lebih baru (mendukung `--path-format=absolute`) |

## Build dan instalasi

**Install ke `GOBIN` (disarankan, semua OS):**

```bash
go install github.com/mdeaupu/gitveyra/cmd/gitveyra@v1.0.0
```

**Build dari source — Windows (PowerShell):**

```powershell
go build -o bin/gitveyra.exe ./cmd/gitveyra
```

**Build dari source — Linux / macOS:**

```bash
go build -o bin/gitveyra ./cmd/gitveyra
```

### Menjalankan `gitveyra` langsung dari mana saja

Setelah menjalankan `go install`, pastikan folder `bin` milik Go sudah terdaftar di `PATH` sistem agar perintah `gitveyra` dapat dipanggil dari repository mana pun tanpa menuliskan path lengkap:

- **Windows (PowerShell):** Tambahkan `%USERPROFILE%\go\bin` (atau hasil `go env GOPATH` ditambah `\bin`) ke *Environment Variables* → `Path`, lalu buka ulang terminal.
- **Linux / macOS:** Tambahkan baris berikut ke `~/.bashrc` atau `~/.zshrc`, lalu jalankan `source` atau buka ulang terminal:

  ```bash
  export PATH="$PATH:$(go env GOPATH)/bin"
  ```

Jika menggunakan hasil `go build` manual, pindahkan binary ke direktori yang sudah ada di `PATH` atau tambahkan direktori `bin/` tersebut ke `PATH`.

Verifikasi dengan membuka terminal baru di folder mana saja lalu jalankan:

```bash
gitveyra version
```

## Menjalankan pengujian

```bash
go test -count=1 ./...
go vet ./...
```

## Penggunaan

```bash
gitveyra <command> [flags]
```

**Daftar command**
- `summary` — Ringkasan singkat repository (branch, status, rentang, total commit, author, file, commit terbaru)
- `activity` — Detail aktivitas: Top-N author, Top-N file, distribusi ekstensi, timeline, commit terbaru, perubahan working tree
- `report` — Laporan Markdown ke file output (di luar repository target)
- `version` — Cetak versi GitVeyra
- `help` — Bantuan umum

### Flag umum

| Flag | Nilai | Keterangan |
|------|-------|------------|
| `--repo PATH` | path direktori | Path direktori repository target (default: direktori saat ini) |
| `--since DATE` | `YYYY-MM-DD` atau RFC3339 dengan offset | Batas bawah inklusif (`[since, until)`) |
| `--until DATE` | `YYYY-MM-DD` atau RFC3339 dengan offset | Batas atas eksklusif (`[since, until)`) |
| `--last ND` | `Nd`, mis. `7d` | Rentang `N` hari terakhir relatif terhadap waktu eksekusi; tidak dapat digabung dengan `--since`/`--until` |
| `--author PATTERN` | teks | Filter substring case-sensitive pada nama atau email author mentah |
| `--path PATHSPEC` | pathspec | Filter commit yang menyentuh path; literal pathspec (tanpa glob/magic) |
| `--no-merges` | flag | Kecualikan merge commit dari riwayat yang dianalisis |
| `--numstat` | flag | Hitung statistik baris ditambahkan/dihapus (opt-in; dihitung Git secara internal) |
| `--top N` | `1..100` | Jumlah author dan file teratas (default 5) |
| `--format FORMAT` | `table`, `json`, `markdown` | Format output `summary`/`activity` (default `table`); `report` hanya menerima `markdown` |
| `--color WHEN` | `auto`, `always`, `never` | Kebijakan warna ANSI (default `auto`) |
| `--plain` | flag | Paksa output tanpa warna dan tanpa karakter Unicode (ASCII) |
| `--ascii` | flag | Paksa output hanya karakter ASCII |

**Flag khusus untuk `report`:**
- `--output PATH` — Path file laporan Markdown (default `./gitveyra-report.md`); harus berada di luar repository target.
- `--force` — Izinkan menimpa file regular yang sudah ada.

### Warna terminal dan deteksi TTY

Urutan prioritas menurun:
1. `--format json|markdown` — ANSI tidak pernah aktif, termasuk dengan `--color always`.
2. `--plain` — tanpa warna dan memaksa tampilan ASCII.
3. `--color never` — tanpa warna.
4. `--color always` — warna aktif untuk format `table` (mengalahkan `NO_COLOR`/`TERM=dumb`), kecuali `--plain` atau format `json|markdown`.
5. `NO_COLOR` tidak kosong — menonaktifkan warna pada mode `auto`.
6. `TERM=dumb` — menonaktifkan warna pada mode `auto`.
7. Deteksi TTY pada `stdout` (`*os.File` yang merupakan character device).

Tanpa warna, status `[OK]`/`[INFO]`/`[WARN]`/`[ERROR]`, tabel, dan laporan Markdown tetap terbaca. `--plain` dan `--ascii` juga menghindari karakter blok Unicode pada grafik.

## Contoh penggunaan

```bash
# Cek versi
gitveyra version

# Ringkasan dengan statistik baris opt-in
gitveyra summary --repo . --numstat

# Aktivitas 7 hari terakhir (relatif terhadap waktu eksekusi)
gitveyra activity --repo . --last 7d

# Ringkasan dalam JSON
gitveyra summary --repo . --last 7d --format json

# Laporan Markdown dengan statistik baris (Windows PowerShell)
gitveyra report --repo . --numstat --output "$env:TEMP\gitveyra-report.md" --force

# Laporan Markdown dengan statistik baris (Linux / macOS)
gitveyra report --repo . --numstat --output "/tmp/gitveyra-report.md" --force

# Kombinasi beberapa filter
gitveyra summary --repo . --last 30d --author alice --path internal/cli --no-merges --plain
```

### Contoh output

> **Screenshot:** tambahkan tangkapan layar terminal berwarna (mis. `activity --color always`) di sini nanti, setelah aset gambar tersedia. Contoh di bawah menggunakan data dummy dan mode `--plain` agar mudah dibaca di semua perangkat.

**`version`**

```text
gitveyra 1.0.0 (commit a1b2c3d4e5f6)
```

**`summary --repo . --numstat --plain`**

```text
[OK] Ringkasan Repository GitVeyra
------------------------------------------------------------
Repository    : /path/to/sample-repo
Branch        : main
Working tree  : clean
Periode input : --since (tidak diisi), --until (tidak diisi)
Rentang       : [(tanpa batas bawah), (tanpa batas atas)) (until eksklusif)
Filter aktif  : --numstat
Total commit  : 14
Total baris   : +1840 / -209
Author        : 2 author
File teratas  :
  - internal/analyzer/analyzer.go (4 perubahan)
  - internal/cli/cli.go (3 perubahan)
  - internal/cli/cli_test.go (3 perubahan)
  - internal/models/types.go (2 perubahan)
  - .gitignore (2 perubahan)
Commit terbaru:
  a1b2c3d  2026-12-29 09:00:00 +07:00  Alice Example <alice@example.com>  feat(cli): wire flags, version subcommand, and TTY color detection  (+240/-29)

[INFO] Kebijakan merge: merge commit dihitung dalam total commit dan aktivitas author, tetapi dikecualikan dari frekuensi perubahan file; perubahan yang hanya muncul saat resolusi konflik merge tidak terhitung dalam frekuensi file.
[INFO] Catatan: statistik aktivitas (commit, author, file) adalah indikator aktivitas metadata, bukan ukuran kualitas kode, produktivitas, atau kontribusi individual developer. GitVeyra tidak membaca isi file untuk analisis dan tidak melakukan code review atau security scanning.
Hint: jalankan 'gitveyra activity --repo /path/to/sample-repo' untuk rincian, atau 'gitveyra report --repo /path/to/sample-repo' untuk laporan Markdown.
```

**`activity --repo . --last 7d --plain`**

```text
[OK] Aktivitas Repository GitVeyra
------------------------------------------------------------
Repository    : /path/to/sample-repo
Branch        : main
Working tree  : clean
Periode input : --since (tidak diisi), --until (tidak diisi), --last 7d
Rentang       : [2026-12-22 09:00:00 +07:00, 2026-12-29 09:00:00 +07:00) (until eksklusif)
Filter aktif  : --last 7d
Total commit  : 14

Author (2):
  1. Alice Example <alice@example.com> - 10 commit
  2. Bob Developer <bob@example.com> - 4 commit

File sering berubah (5):
  1. internal/analyzer/analyzer.go - 4 perubahan
  2. internal/cli/cli.go - 3 perubahan
  3. internal/cli/cli_test.go - 3 perubahan
  4. internal/models/types.go - 2 perubahan
  5. .gitignore - 2 perubahan

Distribusi ekstensi (4):
  Ekstensi    File  Commit
  .go           16      13
  .gitignore     1       2
  .md            1       1
  .mod           1       1

Timeline (granularitas daily, 3 bucket):
  Periode     Commit  Grafik
  2026-12-24       2  ####................
  2026-12-28       9  ##################..
  2026-12-29       3  ######..............

Commit terbaru:
  1. a1b2c3d  2026-12-29 09:00:00 +07:00  Alice Example <alice@example.com>  feat(cli): wire flags, version subcommand, and TTY color detection
  2. b2c3d4e  2026-12-28 21:15:00 +07:00  Alice Example <alice@example.com>  feat(formatter): add table/json/markdown renderers and color policy
  3. c3d4e5f  2026-12-28 18:40:00 +07:00  Bob Developer <bob@example.com>  feat(analyzer): add filters, numstat totals, and timeline
  4. d4e5f6a  2026-12-28 15:10:00 +07:00  Alice Example <alice@example.com>  feat(gitreader): add opt-in numstat and literal pathspec support
  5. e5f6a7b  2026-12-24 10:05:00 +07:00  Bob Developer <bob@example.com>  docs: add initial README

  Detail commit terbaru:
  Hash    : a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0
  Author  : Alice Example <alice@example.com>
  Tanggal : 2026-12-29 09:00:00 +07:00
  Merge   : tidak
  Subjek  : feat(cli): wire flags, version subcommand, and TTY color detection

Perubahan working tree (0):
  (clean, tidak ada perubahan)

[INFO] Kebijakan merge: merge commit dihitung dalam total commit dan aktivitas author, tetapi dikecualikan dari frekuensi perubahan file; perubahan yang hanya muncul saat resolusi konflik merge tidak terhitung dalam frekuensi file.
[INFO] Catatan: statistik aktivitas (commit, author, file) adalah indikator aktivitas metadata, bukan ukuran kualitas kode, produktivitas, atau kontribusi individual developer. GitVeyra tidak membaca isi file untuk analisis dan tidak melakukan code review atau security scanning.
```

**`summary --repo . --last 7d --format json`** (potongan contoh)

```json
{
  "schema_version": "1.0",
  "version": "1.0.0",
  "filters": {
    "since": "",
    "until": "",
    "last": "7d",
    "author": "",
    "path": "",
    "no_merges": false,
    "numstat": false
  },
  "summary": {
    "repo": {
      "path": "/path/to/sample-repo",
      "branch": "main",
      "head_oid": "a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0",
      "detached": false,
      "unborn": false,
      "is_dirty": false,
      "changes": [],
      "checked_at": "2026-12-29T09:00:00+07:00"
    },
    "total_commits": 14,
    "since": "2026-12-22T09:00:00+07:00",
    "until": "2026-12-29T09:00:00+07:00",
    "since_input": "",
    "until_input": "",
    "last_input": "7d",
    "author_filter": "",
    "path_filter": "",
    "no_merges": false,
    "numstat": false,
    "lines_added": 0,
    "lines_deleted": 0,
    "authors": [
      {
        "name": "Alice Example",
        "email": "alice@example.com",
        "commit_count": 10
      },
      {
        "name": "Bob Developer",
        "email": "bob@example.com",
        "commit_count": 4
      }
    ]
  }
}
```

Catatan: hasil filter tanpa commit akan men-serialize slice kosong sebagai `[]` (misalnya `"authors": []`, `"top_files": []`, `"recent_commits": []`, `"buckets": []`) dan `"latest_commit": null`.

Distribusi commit per jam (`by_hour`, 24 entri) dan per hari dalam seminggu (`by_day_of_week`, 7 entri) saat ini tersedia di output JSON (`--format json`) dan belum ditampilkan sebagai bagian tersendiri pada output tabel maupun laporan Markdown.

**`report --repo . --numstat --output "/tmp/gitveyra-report.md" --force`**

```text
[OK] Laporan Markdown ditulis ke: /tmp/gitveyra-report.md
```

Potongan isi laporan Markdown yang dihasilkan:

```markdown
# Laporan Aktivitas Repository GitVeyra

## Ringkasan Repository

| Item | Nilai |
| --- | --- |
| Path repository | /path/to/sample-repo |
| Branch | main |
| Working tree | clean |
| Total commit | 14 |
| Jumlah author (Top-N) | 2 |
| File unik (Top-N) | 5 |
| Baris ditambahkan | +1840 |
| Baris dihapus | -209 |
| Waktu pembuatan | 2026-12-29 09:00:00 +07:00 (UTC: 2026-12-29 02:00:00 UTC) |

## Periode Analisis

- Input `--since`: (tidak diisi)
- Input `--until`: (tidak diisi)
- Batas bawah (inklusif): (tidak ada batas bawah)
- Batas atas (eksklusif): (tidak ada batas atas)
- Filter aktif: --numstat

[...]

## Commit Terbaru

| # | Hash | Tanggal | Author | Merge | Subjek | File | Baris |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | a1b2c3d | 2026-12-29 09:00:00 +07:00 | Alice Example <alice@example.com> | - | feat(cli): wire flags, version subcommand, and TTY color detection | 2 | +240/-29 |

[...]

## Batas Interpretasi Statistik

Catatan: statistik aktivitas (commit, author, file) adalah indikator aktivitas metadata, bukan ukuran kualitas kode, produktivitas, atau kontribusi individual developer. GitVeyra tidak membaca isi file untuk analisis dan tidak melakukan code review atau security scanning.

GitVeyra hanya membaca metadata dan riwayat Git lokal secara read-only, tidak mengirim data ke layanan eksternal, dan tidak menilai kualitas kode maupun produktivitas developer.
```

## Exit code

| Kode | Arti |
|------|------|
| 0 | Berhasil (termasuk help, version, repository kosong, filter tanpa hasil) |
| 1 | Command, flag, argumen, nilai `--top`/`--last`, format/warna, atau tanggal/filter tidak valid |
| 2 | Repository tidak valid/bare, Git tidak tersedia/timeout/versi tidak didukung, command Git gagal, atau output malformed |
| 3 | Gagal menulis laporan (di dalam repo target, sudah ada tanpa `--force`, symlink/direktori, induk tidak ada, I/O gagal) |
| 4 | Error internal yang tidak terklasifikasi |

## Struktur proyek

```text
cmd/gitveyra/      # Titik masuk CLI (main.go)
internal/          # Paket inti
  analyzer/        # Filter tanggal/author/path/no-merges, numstat totals, timeline, Top-N, ActivitySummary
  cli/             # Parsing flag, subcommand version, orkestrasi, warna/TTY, exit code
  formatter/       # Rendering table/json/markdown, kebijakan warna, grafik, disclaimer
  gitreader/       # Eksekusi Git read-only (termasuk --numstat/--literal-pathspecs) dan parsing NUL-delimited
  models/          # Model data internal (RepoInfo, CommitRecord, ActivitySummary, dst.)
  resolver/        # Validasi path dan resolusi root repository Git
  writer/          # Validasi lokasi output dan penulisan file Markdown
```

## Keputusan teknis

- **Pure Go standard library, zero dependency:** tidak ada dependensi eksternal di `go.mod`; semua fitur CLI, parsing Git, analyzer, dan renderer dibangun dengan paket standar Go.
- **Read-only dan sanitasi environment:** perintah Git dijalankan dengan argumen terpisah (tanpa shell), dan variabel `GIT_*` dari environment pengguna disaring sebelum dipanggil; Git dijalankan dengan `GIT_TERMINAL_PROMPT=0` dan `GIT_OPTIONAL_LOCKS=0` agar tidak pernah menulis atau meminta interaksi.
- **Parsing NUL-delimited:** output `git status --porcelain=v2 -z`, `git log` metadata, daftar file, dan `--numstat` diparse berbasis pemisah NUL sehingga path atau nama author dengan spasi, newline, dan karakter khusus tetap akurat.
- **Penulisan file atomik:** laporan Markdown ditulis ke file sementara di direktori tujuan lalu di-rename, dengan validasi path agar tidak pernah menulis ke dalam repository target dan tidak menimpa file tanpa `--force`.
- **Deterministik dan lokal:** urutan author/file stabil, output JSON memakai `schema_version`, dan tidak ada network call, telemetry, maupun pembacaan isi source code.

## Batasan dan interpretasi

- Statistik aktivitas (commit, author, file) dan statistik baris (`--numstat`) adalah indikator aktivitas metadata, **bukan** ukuran kualitas kode, produktivitas, atau kontribusi individual developer.
- `--numstat` tidak aktif secara default. Jika aktif, Git menghitung jumlah baris ditambahkan/dihapus secara internal dan GitVeyra hanya membaca metadata `added`/`deleted`/path; GitVeyra tidak membaca, menyimpan, atau menampilkan isi file source. File biner (`-` pada numstat) dihitung 0 baris, merge commit tidak menyumbang baris, dan rename dihitung sebagai hapus (`D`) + tambah (`A`) karena rename detection dinonaktifkan.
- `--last <N>d` memakai rentang `[now - N*24h, now)` dengan `now` adalah instant saat command dijalankan; nilainya relatif terhadap waktu eksekusi, bukan batas hari kalender. `--last` saling eksklusif dengan `--since` dan `--until`.
- `--author` mencocokkan substring secara **case-sensitive** pada nama (`%an`) atau email (`%ae`) mentah; tidak ada normalisasi, trim, case folding, atau penggabungan identitas author otomatis.
- `--path` memakai **literal pathspec** (`--literal-pathspecs`): tanpa globbing atau pathspec magic. Backslash Windows dinormalisasi ke `/` sebelum dikirim ke Git, dan pathspec yang sama dipakai pada semua perintah `git log`.
- `--no-merges` mengecualikan merge commit dari total commit, author, dan daftar commit terbaru; frekuensi file memang hanya dihitung dari commit non-merge.
- Merge commit dihitung dalam total commit dan aktivitas author, tetapi **dikecualikan** dari frekuensi perubahan file; perubahan yang hanya muncul saat resolusi konflik merge tidak terhitung dalam frekuensi file.
- Rename dilaporkan sebagai hapus (`D`) + tambah (`A`) tanpa membandingkan isi blob.
- Rentang waktu bersifat setengah terbuka `[since, until)`: `since` inklusif, `until` eksklusif. Tanggal saja (`YYYY-MM-DD`) ditafsirkan sebagai pukul 00.00 di zona waktu lokal mesin; timestamp RFC3339 dengan offset dipertahankan sesuai offset aslinya.
- Laporan Markdown tidak ditimpa tanpa `--force`, dan tidak boleh berada di dalam repository target. `report` hanya menghasilkan Markdown di file; format `json`/`table` tidak tersedia untuk `report`.
- Output JSON memakai `schema_version: "1.0"` dan mengosongkan slice sebagai `[]`; nilai pointer yang tidak ada (mis. `latest_commit` saat tidak ada commit) dapat bernilai `null`.
- GitVeyra tidak melakukan network call, telemetry, code review, atau security scanning.

## Tentang proyek

GitVeyra merupakan proyek portfolio developer tooling. README ini memuat panduan penggunaan, gambaran fitur, contoh output, serta batasan analisis yang perlu diketahui pengguna.

## Lisensi

GitVeyra dirilis di bawah [MIT License](LICENSE).