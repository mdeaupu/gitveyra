package gitreader

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mdeaupu/gitveyra/internal/models"
)

type Reader struct {
	runner *Runner
	root   string
}

func NewReader(r *Runner, root string) *Reader {
	return &Reader{
		runner: r,
		root:   root,
	}
}

// ReadOptions mengatur perilaku pembacaan repository Git.
type ReadOptions struct {
	// NumStat meminta statistik baris (ditambahkan/dihapus) per commit
	// melalui git log --numstat, menggantikan kunjungan --name-status.
	NumStat bool
	// Path membatasi hasil hanya pada commit yang menyentuh pathspec ini.
	// String kosong berarti tidak ada filter pathspec.
	Path string
}

// ReadWithOptions membaca metadata repository dengan opsi tambahan.
func (r *Reader) ReadWithOptions(ctx context.Context, opts ReadOptions) (models.RepoInfo, []models.CommitRecord, error) {
	if r == nil || r.runner == nil {
		return models.RepoInfo{}, nil, fmt.Errorf("gitreader: runner Git tidak tersedia")
	}

	checkedAt := time.Now()
	statusOut, _, err := r.runner.run(ctx,
		"--no-pager", "--no-optional-locks", "-C", r.root,
		"-c", "core.fsmonitor=false",
		"status", "--porcelain=v2", "-z", "--branch", "--no-renames", "--untracked-files=normal",
	)
	if err != nil {
		return models.RepoInfo{}, nil, err
	}

	repo, err := parseStatusOutput(statusOut)
	if err != nil {
		return models.RepoInfo{}, nil, err
	}
	repo.Path = r.root
	repo.CheckedAt = checkedAt

	if repo.Unborn {
		return repo, []models.CommitRecord{}, nil
	}
	if !isValidHash(repo.HeadOID) {
		return models.RepoInfo{}, nil, fmt.Errorf("%w: HeadOID %q bukan hash heksadesimal yang valid", ErrMalformedOutput, repo.HeadOID)
	}

	pathspec, err := normalizePathspec(opts.Path)
	if err != nil {
		return models.RepoInfo{}, nil, err
	}

	// Metadata commit (author, email, tanggal, subjek, orang tua) — selalu dijalankan.
	metadataArgs := []string{
		"--no-pager", "--no-optional-locks", "-C", r.root,
		"log", "-z", "--encoding=UTF-8", "--no-show-signature", "--no-color", "--no-decorate", "--no-notes",
		"--format=%H%x00%an%x00%ae%x00%aI%x00%P%x00%s",
	}
	metadataArgs = appendPathspecArgs(metadataArgs, pathspec, repo.HeadOID)
	metadataOut, _, err := r.runner.run(ctx, metadataArgs...)
	if err != nil {
		return models.RepoInfo{}, nil, err
	}

	commits, err := parseMetadataOutput(metadataOut)
	if err != nil {
		return models.RepoInfo{}, nil, err
	}
	if len(commits) == 0 && pathspec == "" {
		return models.RepoInfo{}, nil, fmt.Errorf("%w: metadata commit kosong untuk HeadOID %s", ErrMalformedOutput, repo.HeadOID)
	}

	if opts.NumStat {
		numstatArgs := []string{
			"--no-pager", "--no-optional-locks", "-C", r.root,
			"log", "-z", "--encoding=UTF-8", "--no-show-signature", "--no-color", "--no-decorate", "--no-notes", "--no-merges",
			"--format=%x1e%H", "--numstat", "--no-renames", "--no-ext-diff", "--no-textconv",
		}
		numstatArgs = appendPathspecArgs(numstatArgs, pathspec, repo.HeadOID)
		numstatOut, _, err := r.runner.run(ctx, numstatArgs...)
		if err != nil {
			return models.RepoInfo{}, nil, err
		}

		numstatByHash, err := parseNumStatOutput(numstatOut)
		if err != nil {
			return models.RepoInfo{}, nil, err
		}

		indexByHash := make(map[string]int, len(commits))
		for i := range commits {
			indexByHash[commits[i].Hash] = i
		}
		for hash, ns := range numstatByHash {
			idx, ok := indexByHash[hash]
			if !ok {
				continue
			}
			if commits[idx].IsMerge {
				continue
			}
			commits[idx].Files = ns.Files
			commits[idx].LinesAdded = ns.LinesAdded
			commits[idx].LinesDeleted = ns.LinesDeleted
		}
	} else {
		filesArgs := []string{
			"--no-pager", "--no-optional-locks", "-C", r.root,
			"log", "-z", "--encoding=UTF-8", "--no-show-signature", "--no-color", "--no-decorate", "--no-notes", "--no-merges",
			"--format=%x1e%H", "--name-status", "--no-renames", "--no-ext-diff", "--no-textconv",
		}
		filesArgs = appendPathspecArgs(filesArgs, pathspec, repo.HeadOID)
		filesOut, _, err := r.runner.run(ctx, filesArgs...)
		if err != nil {
			return models.RepoInfo{}, nil, err
		}

		filesByHash, err := parseFileLogOutput(filesOut)
		if err != nil {
			return models.RepoInfo{}, nil, err
		}

		indexByHash := make(map[string]int, len(commits))
		for i := range commits {
			indexByHash[commits[i].Hash] = i
		}
		for hash, files := range filesByHash {
			idx, ok := indexByHash[hash]
			if !ok {
				return models.RepoInfo{}, nil, fmt.Errorf("%w: hash commit file %q tidak ditemukan pada metadata", ErrMalformedOutput, hash)
			}
			if commits[idx].IsMerge {
				continue
			}
			if len(files) > 0 {
				commits[idx].Files = files
			}
		}
	}

	return repo, commits, nil
}

// Read adalah kompatibilitas mundur dengan v1.0.0; setara dengan
// ReadWithOptions(ctx, ReadOptions{}).
func (r *Reader) Read(ctx context.Context) (models.RepoInfo, []models.CommitRecord, error) {
	return r.ReadWithOptions(ctx, ReadOptions{})
}

func appendPathspecArgs(args []string, pathspec, headOID string) []string {
	args = append(args, headOID)
	if pathspec != "" {
		// --literal-pathspecs adalah opsi global Git; harus ditempatkan sebelum
		// subcommand log (args[0]="--no-pager", args[1]="--no-optional-locks").
		result := make([]string, 0, len(args)+2)
		result = append(result, args[:2]...)
		result = append(result, "--literal-pathspecs")
		result = append(result, args[2:]...)
		result = append(result, "--", pathspec)
		return result
	}
	args = append(args, "--")
	return args
}

// normalizePathspec menormalisasi path: backslash diganti slash,
// karakter NUL dan path hanya-whitespace ditolak. String kosong berarti
// tidak ada pathspec (seluruh file).
func normalizePathspec(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	if strings.ContainsRune(path, '\x00') {
		return "", fmt.Errorf("%w: path mengandung karakter NUL", ErrMalformedOutput)
	}
	normalized := strings.ReplaceAll(path, "\\", "/")
	if strings.TrimSpace(normalized) == "" {
		return "", fmt.Errorf("%w: path hanya berisi whitespace", ErrMalformedOutput)
	}
	return normalized, nil
}

func parseStatusOutput(raw string) (models.RepoInfo, error) {
	var repo models.RepoInfo
	if raw == "" {
		return repo, fmt.Errorf("%w: output status kosong", ErrMalformedOutput)
	}
	if !strings.HasSuffix(raw, "\x00") {
		return repo, fmt.Errorf("%w: output status tidak diakhiri NUL", ErrMalformedOutput)
	}
	tokens := splitNULTokens(raw)
	if len(tokens) == 0 {
		return repo, fmt.Errorf("%w: output status kosong", ErrMalformedOutput)
	}

	seenOID := false
	seenHead := false
	seenEntry := false

	for i := 0; i < len(tokens); i++ {
		token := tokens[i]
		if token == "" {
			return repo, fmt.Errorf("%w: record status kosong", ErrMalformedOutput)
		}
		if strings.HasPrefix(token, "#") {
			if seenEntry {
				return repo, fmt.Errorf("%w: header branch muncul setelah entri status", ErrMalformedOutput)
			}
			switch {
			case token == "# branch.oid (initial)":
				if seenOID {
					return repo, fmt.Errorf("%w: header branch.oid duplikat", ErrMalformedOutput)
				}
				seenOID = true
				repo.Unborn = true
				repo.HeadOID = ""
			case strings.HasPrefix(token, "# branch.oid "):
				if seenOID {
					return repo, fmt.Errorf("%w: header branch.oid duplikat", ErrMalformedOutput)
				}
				value := strings.TrimPrefix(token, "# branch.oid ")
				if !isValidHash(value) {
					return repo, fmt.Errorf("%w: HeadOID status tidak valid %q", ErrMalformedOutput, value)
				}
				seenOID = true
				repo.HeadOID = value
			case token == "# branch.head (detached)":
				if seenHead {
					return repo, fmt.Errorf("%w: header branch.head duplikat", ErrMalformedOutput)
				}
				seenHead = true
				repo.Detached = true
				repo.Branch = ""
			case strings.HasPrefix(token, "# branch.head "):
				if seenHead {
					return repo, fmt.Errorf("%w: header branch.head duplikat", ErrMalformedOutput)
				}
				value := strings.TrimPrefix(token, "# branch.head ")
				if value == "" {
					return repo, fmt.Errorf("%w: nama branch kosong", ErrMalformedOutput)
				}
				seenHead = true
				repo.Branch = value
				repo.Detached = false
			case strings.HasPrefix(token, "# branch.upstream "):
				if strings.TrimPrefix(token, "# branch.upstream ") == "" {
					return repo, fmt.Errorf("%w: nama upstream kosong", ErrMalformedOutput)
				}
			case strings.HasPrefix(token, "# branch.ab "):
				if !isValidBranchAB(strings.TrimPrefix(token, "# branch.ab ")) {
					return repo, fmt.Errorf("%w: header branch.ab tidak valid %q", ErrMalformedOutput, token)
				}
			default:
				return repo, fmt.Errorf("%w: header status tidak dikenali %q", ErrMalformedOutput, token)
			}
			continue
		}

		if !seenOID || !seenHead {
			return repo, fmt.Errorf("%w: entri status muncul sebelum header branch lengkap", ErrMalformedOutput)
		}
		seenEntry = true

		switch {
		case strings.HasPrefix(token, "? "):
			path := token[2:]
			if path == "" {
				return repo, fmt.Errorf("%w: path untracked kosong", ErrMalformedOutput)
			}
			repo.IsDirty = true
			repo.Changes = append(repo.Changes, "?? "+path)
		case strings.HasPrefix(token, "! "):
			path := token[2:]
			if path == "" {
				return repo, fmt.Errorf("%w: path ignored kosong", ErrMalformedOutput)
			}
		case token == "?" || token == "!":
			return repo, fmt.Errorf("%w: record status tanpa path %q", ErrMalformedOutput, token)
		case strings.HasPrefix(token, "1 "):
			fields := strings.SplitN(token, " ", 9)
			if len(fields) != 9 || !isValidXY(fields[1]) || fields[1] == ".." || len(fields[2]) != 4 {
				return repo, fmt.Errorf("%w: record ordinary status tidak valid %q", ErrMalformedOutput, token)
			}
			for _, field := range fields[3:8] {
				if field == "" {
					return repo, fmt.Errorf("%w: field ordinary status kosong %q", ErrMalformedOutput, token)
				}
			}
			path := fields[8]
			if path == "" {
				return repo, fmt.Errorf("%w: path ordinary status kosong", ErrMalformedOutput)
			}
			repo.IsDirty = true
			repo.Changes = append(repo.Changes, compactStatus(fields[1])+" "+path)
		case strings.HasPrefix(token, "2 "):
			fields := strings.SplitN(token, " ", 10)
			if len(fields) != 10 || !isValidXY(fields[1]) || fields[1] == ".." || len(fields[2]) != 4 || fields[8] == "" {
				return repo, fmt.Errorf("%w: record rename status tidak valid %q", ErrMalformedOutput, token)
			}
			for _, field := range fields[3:8] {
				if field == "" {
					return repo, fmt.Errorf("%w: field rename status kosong %q", ErrMalformedOutput, token)
				}
			}
			path := fields[9]
			if path == "" || i+1 >= len(tokens) {
				return repo, fmt.Errorf("%w: record rename status tidak memiliki path lengkap", ErrMalformedOutput)
			}
			origPath := tokens[i+1]
			if origPath == "" {
				return repo, fmt.Errorf("%w: path asal rename kosong", ErrMalformedOutput)
			}
			i++
			repo.IsDirty = true
			repo.Changes = append(repo.Changes, compactStatus(fields[1])+" "+path)
		case strings.HasPrefix(token, "u "):
			fields := strings.SplitN(token, " ", 11)
			if len(fields) != 11 || !isValidXY(fields[1]) || len(fields[2]) != 4 {
				return repo, fmt.Errorf("%w: record unmerged status tidak valid %q", ErrMalformedOutput, token)
			}
			for _, field := range fields[3:10] {
				if field == "" {
					return repo, fmt.Errorf("%w: field unmerged status kosong %q", ErrMalformedOutput, token)
				}
			}
			path := fields[10]
			if path == "" {
				return repo, fmt.Errorf("%w: path unmerged status kosong", ErrMalformedOutput)
			}
			repo.IsDirty = true
			repo.Changes = append(repo.Changes, compactStatus(fields[1])+" "+path)
		default:
			return repo, fmt.Errorf("%w: record status tidak dikenali %q", ErrMalformedOutput, token)
		}
	}

	if !seenOID || !seenHead {
		return repo, fmt.Errorf("%w: header branch.oid atau branch.head tidak ditemukan", ErrMalformedOutput)
	}
	return repo, nil
}

func parseMetadataOutput(raw string) ([]models.CommitRecord, error) {
	if raw == "" {
		return []models.CommitRecord{}, nil
	}
	if !strings.HasSuffix(raw, "\x00") {
		return nil, fmt.Errorf("%w: output metadata tidak diakhiri NUL", ErrMalformedOutput)
	}
	tokens := splitNULTokens(raw)
	if len(tokens)%6 != 0 {
		return nil, fmt.Errorf("%w: metadata commit harus memiliki enam field (ditemukan %d field)", ErrMalformedOutput, len(tokens))
	}

	commits := make([]models.CommitRecord, 0, len(tokens)/6)
	for i := 0; i < len(tokens); i += 6 {
		hash := tokens[i]
		if !isValidHash(hash) {
			return nil, fmt.Errorf("%w: hash commit metadata tidak valid %q", ErrMalformedOutput, hash)
		}
		date, err := time.Parse(time.RFC3339, tokens[i+3])
		if err != nil {
			return nil, fmt.Errorf("%w: author date %q tidak valid: %v", ErrMalformedOutput, tokens[i+3], err)
		}
		isMerge := false
		if tokens[i+4] != "" {
			parents := strings.Split(tokens[i+4], " ")
			for _, parent := range parents {
				if !isValidHash(parent) {
					return nil, fmt.Errorf("%w: hash parent tidak valid %q", ErrMalformedOutput, parent)
				}
			}
			isMerge = len(parents) > 1
		}
		commits = append(commits, models.CommitRecord{
			Hash:    hash,
			Author:  tokens[i+1],
			Email:   tokens[i+2],
			Date:    date,
			Subject: tokens[i+5],
			IsMerge: isMerge,
		})
	}
	return commits, nil
}

func parseFileLogOutput(raw string) (map[string][]string, error) {
	result := make(map[string][]string)
	if raw == "" {
		return result, nil
	}
	if !strings.HasSuffix(raw, "\x00") {
		return nil, fmt.Errorf("%w: output daftar file tidak diakhiri NUL", ErrMalformedOutput)
	}
	tokens := splitNULTokens(raw)
	if len(tokens) == 0 {
		return result, nil
	}

	currentHash := ""
	expectingHeader := true
	firstEntry := false

	for i := 0; i < len(tokens); {
		token := tokens[i]
		if expectingHeader {
			if !strings.HasPrefix(token, "\x1e") {
				return nil, fmt.Errorf("%w: header commit file tidak diawali marker record", ErrMalformedOutput)
			}
			hash := token[1:]
			if !isValidHash(hash) {
				return nil, fmt.Errorf("%w: hash commit file tidak valid %q", ErrMalformedOutput, hash)
			}
			currentHash = hash
			result[currentHash] = nil
			expectingHeader = false
			firstEntry = true
			i++
			continue
		}

		if strings.HasPrefix(token, "\x1e") {
			expectingHeader = true
			continue
		}

		statusToken := token
		if firstEntry {
			statusToken = stripEntryLineBreak(statusToken)
			firstEntry = false
		}
		if !isValidFileStatus(statusToken) {
			return nil, fmt.Errorf("%w: status file tidak valid %q", ErrMalformedOutput, statusToken)
		}
		if i+1 >= len(tokens) {
			return nil, fmt.Errorf("%w: status file %q tidak memiliki path", ErrMalformedOutput, statusToken)
		}
		path := tokens[i+1]
		if path == "" {
			return nil, fmt.Errorf("%w: path file kosong pada commit %s", ErrMalformedOutput, currentHash)
		}
		result[currentHash] = append(result[currentHash], path)
		i += 2
	}
	return result, nil
}

func splitNULTokens(raw string) []string {
	if raw == "" {
		return nil
	}
	tokens := strings.Split(raw, "\x00")
	if strings.HasSuffix(raw, "\x00") {
		tokens = tokens[:len(tokens)-1]
	}
	return tokens
}

func isValidHash(value string) bool {
	if len(value) != 40 && len(value) != 64 {
		return false
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F') {
			continue
		}
		return false
	}
	return true
}

func isValidXY(xy string) bool {
	if len(xy) != 2 {
		return false
	}
	for i := 0; i < 2; i++ {
		switch xy[i] {
		case '.', 'M', 'T', 'A', 'D', 'R', 'C', 'U':
		default:
			return false
		}
	}
	return true
}

func compactStatus(xy string) string {
	var b strings.Builder
	for i := 0; i < len(xy); i++ {
		if xy[i] != '.' {
			b.WriteByte(xy[i])
		}
	}
	return b.String()
}

func isValidFileStatus(value string) bool {
	if len(value) != 1 {
		return false
	}
	switch value[0] {
	case 'A', 'C', 'D', 'M', 'R', 'T', 'U', 'X', 'B':
		return true
	default:
		return false
	}
}

func stripEntryLineBreak(value string) string {
	if strings.HasPrefix(value, "\r\n") {
		return value[2:]
	}
	if strings.HasPrefix(value, "\n") || strings.HasPrefix(value, "\r") {
		return value[1:]
	}
	return value
}

func isValidBranchAB(value string) bool {
	fields := strings.Fields(value)
	if len(fields) != 2 {
		return false
	}
	for _, field := range fields {
		if len(field) < 2 || (field[0] != '+' && field[0] != '-') {
			return false
		}
		for i := 1; i < len(field); i++ {
			if field[i] < '0' || field[i] > '9' {
				return false
			}
		}
	}
	return true
}

// numstatResult adalah hasil pengakumulasi git log --numstat per commit.
type numstatResult struct {
	Files        []string
	LinesAdded   int
	LinesDeleted int
}

// parseNumStatNumber mengurai angka statistik baris. Tanda "-" (file biner
// dalam output --numstat) dianggap 0 baris.
func parseNumStatNumber(s string) (int, error) {
	if s == "-" {
		return 0, nil
	}
	return strconv.Atoi(s)
}

// parseNumStatOutput mengurai output git log -z --format=%x1e%H --numstat.
// Setiap record diawali token \x1e<hash> diikuti oleh nol atau lebih entri
// <added>\t<deleted>\t<path> (diakhiri NUL masing-masing). File biner
// (- \t - \t path) diterima tanpa angka. Output yang tidak sesuai tata
// bahasa menghasilkan error yang membungkus ErrMalformedOutput.
func parseNumStatOutput(raw string) (map[string]numstatResult, error) {
	results := make(map[string]numstatResult)
	if raw == "" {
		return results, nil
	}
	if !strings.HasSuffix(raw, "\x00") {
		return nil, fmt.Errorf("%w: output numstat tidak diakhiri NUL", ErrMalformedOutput)
	}
	tokens := splitNULTokens(raw)
	if len(tokens) == 0 {
		return results, nil
	}

	i := 0
	for i < len(tokens) {
		token := tokens[i]
		if !strings.HasPrefix(token, "\x1e") {
			return nil, fmt.Errorf("%w: entri numstat harus diawali marker record %q", ErrMalformedOutput, token)
		}
		hash := token[1:]
		if !isValidHash(hash) {
			return nil, fmt.Errorf("%w: hash commit numstat tidak valid %q", ErrMalformedOutput, hash)
		}
		i++

		res := numstatResult{}
		for i < len(tokens) && !strings.HasPrefix(tokens[i], "\x1e") {
			entry := stripEntryLineBreak(tokens[i])
			// Token kosong di antara record (artefak NUL berganda) diabaikan.
			if entry == "" {
				i++
				continue
			}
			fields := strings.Split(entry, "\t")
			if len(fields) != 3 {
				return nil, fmt.Errorf("%w: entri numstat harus memiliki tiga field (ditemukan %d): %q", ErrMalformedOutput, len(fields), entry)
			}
			addedStr, delStr, path := fields[0], fields[1], fields[2]
			if path == "" {
				return nil, fmt.Errorf("%w: path numstat kosong pada commit %s", ErrMalformedOutput, hash)
			}
			added, err := parseNumStatNumber(addedStr)
			if err != nil {
				return nil, fmt.Errorf("%w: nilai added tidak valid %q: %v", ErrMalformedOutput, addedStr, err)
			}
			del, err := parseNumStatNumber(delStr)
			if err != nil {
				return nil, fmt.Errorf("%w: nilai deleted tidak valid %q: %v", ErrMalformedOutput, delStr, err)
			}
			res.Files = append(res.Files, path)
			res.LinesAdded += added
			res.LinesDeleted += del
			i++
		}
		results[hash] = res
	}

	return results, nil
}
