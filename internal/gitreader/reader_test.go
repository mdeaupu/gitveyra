package gitreader

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mdeaupu/gitveyra/internal/models"
)

func stage4Env(extra ...string) []string {
	base := os.Environ()
	env := make([]string, 0, len(base)+2+len(extra))
	for _, entry := range base {
		name, _, ok := strings.Cut(entry, "=")
		if ok && strings.HasPrefix(strings.ToUpper(name), "GIT_") {
			continue
		}
		env = append(env, entry)
	}
	env = append(env, "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")
	env = append(env, extra...)
	return env
}

func stage4GitEnv(t *testing.T, dir string, env []string, args ...string) string {
	t.Helper()
	cmdArgs := append([]string{"-C", dir}, args...)
	cmd := exec.Command("git", cmdArgs...)
	cmd.Env = stage4Env(env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v gagal: %v\n%s", args, err, out)
	}
	return string(out)
}

func stage4Git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	return stage4GitEnv(t, dir, nil, args...)
}

func stage4InitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	stage4Git(t, dir, "init", "-q", "-b", "main")
	stage4Git(t, dir, "config", "user.name", "Stage Four User")
	stage4Git(t, dir, "config", "user.email", "stage4@example.com")
	stage4Git(t, dir, "config", "commit.gpgsign", "false")
	stage4Git(t, dir, "config", "core.autocrlf", "false")
	return dir
}

func stage4WriteFile(t *testing.T, dir, rel, content string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll(%q) error = %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile(%q) error = %v", path, err)
	}
}

func stage4CommitAll(t *testing.T, dir, message string, env ...string) string {
	t.Helper()
	stage4GitEnv(t, dir, env, "add", "-A")
	stage4GitEnv(t, dir, env, "commit", "-q", "--no-verify", "-m", message)
	return strings.TrimSpace(stage4Git(t, dir, "rev-parse", "HEAD"))
}

func stage4Runner(t *testing.T) *Runner {
	t.Helper()
	runner, err := NewRunner()
	if err != nil {
		t.Fatalf("NewRunner() error = %v", err)
	}
	return runner
}

func stage4Contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func TestReaderStage4UnbornRepository(t *testing.T) {
	dir := stage4InitRepo(t)
	runner := stage4Runner(t)

	repo, commits, err := NewReader(runner, dir).Read(context.Background())
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if !repo.Unborn {
		t.Error("Unborn = false, want true")
	}
	if repo.HeadOID != "" {
		t.Errorf("HeadOID = %q, want empty", repo.HeadOID)
	}
	if repo.Detached {
		t.Error("Detached = true, want false")
	}
	if repo.Branch != "main" {
		t.Errorf("Branch = %q, want %q", repo.Branch, "main")
	}
	if repo.Path != dir {
		t.Errorf("Path = %q, want %q", repo.Path, dir)
	}
	if repo.CheckedAt.IsZero() {
		t.Error("CheckedAt is zero")
	}
	if len(commits) != 0 {
		t.Fatalf("len(commits) = %d, want 0", len(commits))
	}
}

func TestReaderStage4RepositoryState(t *testing.T) {
	dir := stage4InitRepo(t)
	stage4WriteFile(t, dir, "a.txt", "hello\n")
	dateEnv := "GIT_AUTHOR_DATE=2024-05-06T07:08:09+07:00"
	committerEnv := "GIT_COMMITTER_DATE=2024-05-06T07:08:09+07:00"
	head := stage4CommitAll(t, dir, "initial commit", dateEnv, committerEnv)
	runner := stage4Runner(t)

	repo, commits, err := NewReader(runner, dir).Read(context.Background())
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if repo.Unborn {
		t.Error("Unborn = true, want false")
	}
	if repo.Detached {
		t.Error("Detached = true, want false")
	}
	if repo.Branch != "main" {
		t.Errorf("Branch = %q, want %q", repo.Branch, "main")
	}
	if repo.HeadOID != head {
		t.Errorf("HeadOID = %q, want %q", repo.HeadOID, head)
	}
	if repo.IsDirty {
		t.Errorf("IsDirty = true, want false; Changes = %v", repo.Changes)
	}
	if repo.Path != dir {
		t.Errorf("Path = %q, want %q", repo.Path, dir)
	}
	if repo.CheckedAt.IsZero() {
		t.Error("CheckedAt is zero")
	}
	if len(commits) != 1 {
		t.Fatalf("len(commits) = %d, want 1", len(commits))
	}
	commit := commits[0]
	if commit.Hash != head {
		t.Errorf("Hash = %q, want %q", commit.Hash, head)
	}
	if commit.Author != "Stage Four User" {
		t.Errorf("Author = %q, want %q", commit.Author, "Stage Four User")
	}
	if commit.Email != "stage4@example.com" {
		t.Errorf("Email = %q, want %q", commit.Email, "stage4@example.com")
	}
	if commit.Subject != "initial commit" {
		t.Errorf("Subject = %q, want %q", commit.Subject, "initial commit")
	}
	wantDate, err := time.Parse(time.RFC3339, "2024-05-06T07:08:09+07:00")
	if err != nil {
		t.Fatal(err)
	}
	if !commit.Date.Equal(wantDate) {
		t.Errorf("Date = %v, want instant %v", commit.Date, wantDate)
	}
	if _, offset := commit.Date.Zone(); offset != 7*60*60 {
		t.Errorf("Date offset = %d, want %d", offset, 7*60*60)
	}
	if commit.IsMerge {
		t.Error("IsMerge = true, want false")
	}
	if !stage4Contains(commit.Files, "a.txt") || len(commit.Files) != 1 {
		t.Errorf("Files = %v, want [a.txt]", commit.Files)
	}

	stage4Git(t, dir, "checkout", "-q", "--detach", "HEAD")
	detachedRepo, detachedCommits, err := NewReader(runner, dir).Read(context.Background())
	if err != nil {
		t.Fatalf("Read() detached error = %v", err)
	}
	if !detachedRepo.Detached {
		t.Error("Detached = false, want true")
	}
	if detachedRepo.Branch != "" {
		t.Errorf("Branch = %q, want empty for detached HEAD", detachedRepo.Branch)
	}
	if detachedRepo.HeadOID != head {
		t.Errorf("HeadOID = %q, want %q", detachedRepo.HeadOID, head)
	}
	if len(detachedCommits) != 1 {
		t.Fatalf("len(commits) detached = %d, want 1", len(detachedCommits))
	}
}

func TestReaderStage4WorkingTreeChanges(t *testing.T) {
	dir := stage4InitRepo(t)
	stage4WriteFile(t, dir, "tracked.txt", "one\n")
	stage4CommitAll(t, dir, "initial")
	runner := stage4Runner(t)

	clean, _, err := NewReader(runner, dir).Read(context.Background())
	if err != nil {
		t.Fatalf("Read() clean error = %v", err)
	}
	if clean.IsDirty || len(clean.Changes) != 0 {
		t.Fatalf("clean repo IsDirty = %v, Changes = %v", clean.IsDirty, clean.Changes)
	}

	stage4WriteFile(t, dir, "tracked.txt", "two\n")
	stage4WriteFile(t, dir, "staged.txt", "staged\n")
	stage4Git(t, dir, "add", "staged.txt")
	stage4WriteFile(t, dir, "untracked.txt", "untracked\n")

	dirty, _, err := NewReader(runner, dir).Read(context.Background())
	if err != nil {
		t.Fatalf("Read() dirty error = %v", err)
	}
	if !dirty.IsDirty {
		t.Error("IsDirty = false, want true")
	}
	for _, want := range []string{"M tracked.txt", "A staged.txt", "?? untracked.txt"} {
		if !stage4Contains(dirty.Changes, want) {
			t.Errorf("Changes = %v, missing %q", dirty.Changes, want)
		}
	}
}

func TestReaderStage4RenameAsDeleteAndAdd(t *testing.T) {
	dir := stage4InitRepo(t)
	stage4WriteFile(t, dir, "old name.txt", "content\n")
	stage4CommitAll(t, dir, "initial")
	runner := stage4Runner(t)

	stage4Git(t, dir, "mv", "old name.txt", "new name.txt")
	dirty, _, err := NewReader(runner, dir).Read(context.Background())
	if err != nil {
		t.Fatalf("Read() after mv error = %v", err)
	}
	if !dirty.IsDirty {
		t.Error("IsDirty = false, want true after rename")
	}
	for _, want := range []string{"D old name.txt", "A new name.txt"} {
		if !stage4Contains(dirty.Changes, want) {
			t.Errorf("Changes = %v, missing %q", dirty.Changes, want)
		}
	}
	for _, change := range dirty.Changes {
		if strings.HasPrefix(change, "R") {
			t.Errorf("Changes = %v, rename should be reported as D + A", dirty.Changes)
		}
	}

	stage4Git(t, dir, "commit", "-q", "--no-verify", "-m", "rename file")
	_, commits, err := NewReader(runner, dir).Read(context.Background())
	if err != nil {
		t.Fatalf("Read() after rename commit error = %v", err)
	}
	if len(commits) != 2 {
		t.Fatalf("len(commits) = %d, want 2", len(commits))
	}
	if len(commits[0].Files) != 2 || !stage4Contains(commits[0].Files, "old name.txt") || !stage4Contains(commits[0].Files, "new name.txt") {
		t.Errorf("rename commit Files = %v, want old and new paths", commits[0].Files)
	}
}

func TestReaderStage4SpacesAndUnicodePaths(t *testing.T) {
	dir := stage4InitRepo(t)
	paths := []string{"file with space.txt", "üñî-文件.txt"}
	for _, path := range paths {
		stage4WriteFile(t, dir, path, "content "+path+"\n")
	}
	stage4CommitAll(t, dir, "unicode and space paths")
	runner := stage4Runner(t)

	repo, commits, err := NewReader(runner, dir).Read(context.Background())
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if repo.IsDirty {
		t.Errorf("IsDirty = true, want false; Changes = %v", repo.Changes)
	}
	if len(commits) != 1 {
		t.Fatalf("len(commits) = %d, want 1", len(commits))
	}
	if len(commits[0].Files) != len(paths) {
		t.Fatalf("Files = %v, want %v", commits[0].Files, paths)
	}
	for _, path := range paths {
		if !stage4Contains(commits[0].Files, path) {
			t.Errorf("Files = %v, missing %q", commits[0].Files, path)
		}
	}

	untracked := "untracked space ü.txt"
	stage4WriteFile(t, dir, untracked, "new\n")
	dirty, _, err := NewReader(runner, dir).Read(context.Background())
	if err != nil {
		t.Fatalf("Read() dirty error = %v", err)
	}
	if !stage4Contains(dirty.Changes, "?? "+untracked) {
		t.Errorf("Changes = %v, missing %q", dirty.Changes, "?? "+untracked)
	}
}

func TestReaderStage4SpecialAuthorAndSubject(t *testing.T) {
	dir := stage4InitRepo(t)
	stage4WriteFile(t, dir, "special.txt", "x\n")
	author := `Author "Quote" \\ Name ✓`
	email := "author+special@example.com"
	subject := `Subject with "double quotes", 'single quotes', backslash \ and tab	done`
	env := []string{
		"GIT_AUTHOR_NAME=" + author,
		"GIT_AUTHOR_EMAIL=" + email,
		"GIT_COMMITTER_NAME=" + author,
		"GIT_COMMITTER_EMAIL=" + email,
	}
	stage4CommitAll(t, dir, subject, env...)
	runner := stage4Runner(t)

	_, commits, err := NewReader(runner, dir).Read(context.Background())
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if len(commits) != 1 {
		t.Fatalf("len(commits) = %d, want 1", len(commits))
	}
	if commits[0].Author != author {
		t.Errorf("Author = %q, want %q", commits[0].Author, author)
	}
	if commits[0].Email != email {
		t.Errorf("Email = %q, want %q", commits[0].Email, email)
	}
	if commits[0].Subject != subject {
		t.Errorf("Subject = %q, want %q", commits[0].Subject, subject)
	}
}

func TestReaderStage4EmptyCommit(t *testing.T) {
	dir := stage4InitRepo(t)
	stage4WriteFile(t, dir, "file.txt", "x\n")
	fileCommit := stage4CommitAll(t, dir, "file commit")
	stage4Git(t, dir, "commit", "-q", "--no-verify", "--allow-empty", "-m", "empty commit")
	emptyCommit := strings.TrimSpace(stage4Git(t, dir, "rev-parse", "HEAD"))
	runner := stage4Runner(t)

	_, commits, err := NewReader(runner, dir).Read(context.Background())
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if len(commits) != 2 {
		t.Fatalf("len(commits) = %d, want 2", len(commits))
	}
	if commits[0].Hash != emptyCommit || commits[0].Subject != "empty commit" {
		t.Errorf("newest commit = %+v, want empty commit %s", commits[0], emptyCommit)
	}
	if len(commits[0].Files) != 0 {
		t.Errorf("empty commit Files = %v, want empty", commits[0].Files)
	}
	if commits[1].Hash != fileCommit || !stage4Contains(commits[1].Files, "file.txt") {
		t.Errorf("older commit = %+v, want file commit with file.txt", commits[1])
	}
}

func TestReaderStage4MergeCommit(t *testing.T) {
	dir := stage4InitRepo(t)
	stage4WriteFile(t, dir, "base.txt", "base\n")
	stage4CommitAll(t, dir, "base")
	stage4Git(t, dir, "checkout", "-q", "-b", "side")
	stage4WriteFile(t, dir, "side.txt", "side\n")
	sideCommit := stage4CommitAll(t, dir, "side")
	stage4Git(t, dir, "checkout", "-q", "main")
	stage4WriteFile(t, dir, "main.txt", "main\n")
	mainCommit := stage4CommitAll(t, dir, "main work")
	stage4Git(t, dir, "merge", "-q", "--no-ff", "-m", "merge side", "side")
	mergeCommit := strings.TrimSpace(stage4Git(t, dir, "rev-parse", "HEAD"))
	runner := stage4Runner(t)

	_, commits, err := NewReader(runner, dir).Read(context.Background())
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if len(commits) != 4 {
		t.Fatalf("len(commits) = %d, want 4", len(commits))
	}
	byHash := make(map[string]int, len(commits))
	for i, commit := range commits {
		byHash[commit.Hash] = i
	}
	merge := commits[byHash[mergeCommit]]
	if !merge.IsMerge {
		t.Error("merge commit IsMerge = false, want true")
	}
	if len(merge.Files) != 0 {
		t.Errorf("merge commit Files = %v, want empty", merge.Files)
	}
	for hash, wantPath := range map[string]string{
		sideCommit: "side.txt",
		mainCommit: "main.txt",
	} {
		commit := commits[byHash[hash]]
		if commit.IsMerge {
			t.Errorf("non-merge commit %s IsMerge = true", hash)
		}
		if !stage4Contains(commit.Files, wantPath) {
			t.Errorf("commit %s Files = %v, missing %q", hash, commit.Files, wantPath)
		}
	}
}

func TestReaderStage4ParserMalformedOutput(t *testing.T) {
	hash := strings.Repeat("a", 40)
	otherHash := strings.Repeat("b", 40)
	validHeaders := "# branch.oid " + hash + "\x00# branch.head main\x00"
	metadataRecord := func(hashValue, dateValue string) string {
		return strings.Join([]string{
			hashValue, "Author", "email@example.com", dateValue, "", "subject",
		}, "\x00") + "\x00"
	}

	t.Run("status", func(t *testing.T) {
		cases := map[string]string{
			"empty":                  "",
			"invalid oid":            "# branch.oid not-a-hash\x00# branch.head main\x00",
			"missing head":           "# branch.oid " + hash + "\x00",
			"entry before headers":   "1 .M N... 100644 100644 100644 " + hash + " " + hash + " a.txt\x00",
			"truncated ordinary":     validHeaders + "1 .M N... 100644\x00",
			"missing untracked path": validHeaders + "?\x00",
			"unknown record":         validHeaders + "garbage\x00",
			"empty record":           validHeaders + "\x00\x00",
			"missing terminator":     validHeaders[:len(validHeaders)-1],
		}
		for name, raw := range cases {
			t.Run(name, func(t *testing.T) {
				_, err := parseStatusOutput(raw)
				if !errors.Is(err, ErrMalformedOutput) {
					t.Fatalf("parseStatusOutput() error = %v, want ErrMalformedOutput", err)
				}
			})
		}
	})

	t.Run("metadata", func(t *testing.T) {
		cases := map[string]string{
			"incomplete fields": hash + "\x00Author\x00email@example.com\x00",
			"invalid hash":      metadataRecord("not-a-hash", "2024-01-02T03:04:05+07:00"),
			"invalid date":      metadataRecord(hash, "2024-01-02 03:04:05"),
			"invalid parent": strings.Join([]string{
				hash, "Author", "email@example.com", "2024-01-02T03:04:05+07:00", "not-a-hash", "subject",
			}, "\x00") + "\x00",
			"missing terminator": strings.TrimSuffix(metadataRecord(hash, "2024-01-02T03:04:05+07:00"), "\x00"),
		}
		for name, raw := range cases {
			t.Run(name, func(t *testing.T) {
				_, err := parseMetadataOutput(raw)
				if !errors.Is(err, ErrMalformedOutput) {
					t.Fatalf("parseMetadataOutput() error = %v, want ErrMalformedOutput", err)
				}
			})
		}
	})

	t.Run("file log", func(t *testing.T) {
		marker := "\x1e" + hash + "\x00"
		cases := map[string]string{
			"missing header marker": "A\x00path.txt\x00",
			"invalid header hash":   "\x1e" + "bad" + "\x00",
			"missing path":          marker + "\nA\x00",
			"invalid status":        marker + "\nQ\x00path.txt\x00",
			"empty path":            marker + "\nA\x00\x00",
			"invalid next marker":   marker + "\nA\x00path.txt\x00\x1e" + otherHash + "extra\x00",
			"missing terminator":    strings.TrimSuffix(marker+"\nA\x00path.txt\x00", "\x00"),
		}
		for name, raw := range cases {
			t.Run(name, func(t *testing.T) {
				_, err := parseFileLogOutput(raw)
				if !errors.Is(err, ErrMalformedOutput) {
					t.Fatalf("parseFileLogOutput() error = %v, want ErrMalformedOutput", err)
				}
			})
		}
		t.Run("missing path after newline", func(t *testing.T) {
			_, err := parseFileLogOutput(marker + "\n")
			if !errors.Is(err, ErrMalformedOutput) {
				t.Fatalf("parseFileLogOutput() error = %v, want ErrMalformedOutput", err)
			}
		})
	})
}

func TestReaderStage4FileLogMarkerInsidePath(t *testing.T) {
	hash1 := strings.Repeat("a", 40)
	hash2 := strings.Repeat("b", 40)
	trickyPath := "\x1e" + hash2
	raw := "\x1e" + hash1 + "\x00\r\nA\x00" + trickyPath + "\x00" +
		"\x1e" + hash2 + "\x00"
	files, err := parseFileLogOutput(raw)
	if err != nil {
		t.Fatalf("parseFileLogOutput() error = %v", err)
	}
	if len(files) != 2 {
		t.Fatalf("files = %v, want 2 commit records", files)
	}
	if got := files[hash1]; len(got) != 1 || got[0] != trickyPath {
		t.Errorf("files[%s] = %q, want [%q]", hash1, got, trickyPath)
	}
	if got := files[hash2]; len(got) != 0 {
		t.Errorf("files[%s] = %q, want empty commit", hash2, got)
	}
}

func TestReaderStage4ReadOnly(t *testing.T) {
	dir := stage4InitRepo(t)
	stage4WriteFile(t, dir, "tracked.txt", "one\n")
	stage4CommitAll(t, dir, "base")
	stage4WriteFile(t, dir, "tracked.txt", "two\n")
	stage4WriteFile(t, dir, "staged.txt", "staged\n")
	stage4Git(t, dir, "add", "staged.txt")
	stage4WriteFile(t, dir, "untracked.txt", "untracked\n")
	runner := stage4Runner(t)

	statusArgs := []string{
		"--no-pager", "--no-optional-locks", "-c", "core.fsmonitor=false",
		"status", "--porcelain=v2", "-z", "--branch", "--no-renames", "--untracked-files=normal",
	}
	beforeStatus := stage4Git(t, dir, statusArgs...)
	beforeHead := strings.TrimSpace(stage4Git(t, dir, "rev-parse", "HEAD"))
	indexPath := filepath.Join(dir, ".git", "index")
	beforeIndex, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatalf("ReadFile(index) error = %v", err)
	}

	repo, commits, err := NewReader(runner, dir).Read(context.Background())
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if !repo.IsDirty || len(commits) != 1 {
		t.Fatalf("Read() repo.IsDirty = %v, len(commits) = %d", repo.IsDirty, len(commits))
	}

	afterStatus := stage4Git(t, dir, statusArgs...)
	afterHead := strings.TrimSpace(stage4Git(t, dir, "rev-parse", "HEAD"))
	afterIndex, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatalf("ReadFile(index) after error = %v", err)
	}
	if afterHead != beforeHead {
		t.Errorf("HEAD changed: before %q, after %q", beforeHead, afterHead)
	}
	if afterStatus != beforeStatus {
		t.Errorf("status changed:\nbefore %q\nafter  %q", beforeStatus, afterStatus)
	}
	if !bytes.Equal(beforeIndex, afterIndex) {
		t.Error(".git/index berubah setelah Read")
	}
}

func stage4CommitWithDate(t *testing.T, dir, message, authorDate, committerDate string) string {
	t.Helper()
	env := []string{
		"GIT_AUTHOR_DATE=" + authorDate,
		"GIT_COMMITTER_DATE=" + committerDate,
	}
	stage4Git(t, dir, "add", "-A")
	stage4GitEnv(t, dir, env, "commit", "-q", "--no-verify", "-m", message)
	return strings.TrimSpace(stage4Git(t, dir, "rev-parse", "HEAD"))
}

func TestReaderNumStat(t *testing.T) {
	dir := stage4InitRepo(t)
	runner := stage4Runner(t)

	stage4WriteFile(t, dir, "a.txt", "red\nblue\n")
	stage4WriteFile(t, dir, "file with space.txt", "x\n")
	stage4WriteFile(t, dir, "üñî-文件.txt", "y\n")
	h1 := stage4CommitAll(t, dir, "initial multi-file", "GIT_AUTHOR_DATE=2026-12-01T10:00:00+07:00", "GIT_COMMITTER_DATE=2026-12-01T10:00:00+07:00")

	stage4WriteFile(t, dir, "a.txt", "red\nBLUE\ngreen\n")
	if err := os.WriteFile(filepath.Join(dir, "bin.dat"), []byte{0x00, 0x01, 0x02, 0xFF}, 0o644); err != nil {
		t.Fatalf("os.WriteFile(bin.dat) error = %v", err)
	}
	stage4Git(t, dir, "add", "-A")
	h2 := stage4CommitAll(t, dir, "modify a.txt and add binary", "GIT_AUTHOR_DATE=2026-12-02T11:00:00+07:00", "GIT_COMMITTER_DATE=2026-12-02T11:00:00+07:00")

	stage4GitEnv(t, dir, []string{"GIT_AUTHOR_DATE=2026-12-03T12:00:00+07:00", "GIT_COMMITTER_DATE=2026-12-03T12:00:00+07:00"}, "commit", "-q", "--no-verify", "--allow-empty", "-m", "empty commit")
	h3 := strings.TrimSpace(stage4Git(t, dir, "rev-parse", "HEAD"))

	repo, commits, err := NewReader(runner, dir).ReadWithOptions(context.Background(), ReadOptions{NumStat: true})
	if err != nil {
		t.Fatalf("ReadWithOptions(NumStat) error = %v", err)
	}
	if repo.Unborn {
		t.Error("Unborn = true, want false")
	}
	if len(commits) != 3 {
		t.Fatalf("len(commits) = %d, want 3", len(commits))
	}

	byHash := make(map[string]models.CommitRecord, len(commits))
	for i := range commits {
		byHash[commits[i].Hash] = commits[i]
	}

	c1 := byHash[h1]
	if c1.LinesAdded != 4 || c1.LinesDeleted != 0 {
		t.Errorf("c1 LinesAdded=%d LinesDeleted=%d, want 4/0", c1.LinesAdded, c1.LinesDeleted)
	}
	if len(c1.Files) != 3 {
		t.Errorf("c1 Files=%v, want 3 entries", c1.Files)
	}
	for _, p := range []string{"a.txt", "file with space.txt", "üñî-文件.txt"} {
		if !stage4Contains(c1.Files, p) {
			t.Errorf("c1 Files=%v missing %q", c1.Files, p)
		}
	}

	c2 := byHash[h2]
	if c2.LinesAdded != 2 || c2.LinesDeleted != 1 {
		t.Errorf("c2 LinesAdded=%d LinesDeleted=%d, want 2/1", c2.LinesAdded, c2.LinesDeleted)
	}
	if len(c2.Files) != 2 {
		t.Errorf("c2 Files=%v, want 2 entries", c2.Files)
	}
	if !stage4Contains(c2.Files, "a.txt") || !stage4Contains(c2.Files, "bin.dat") {
		t.Errorf("c2 Files=%v, want a.txt and bin.dat", c2.Files)
	}

	c3 := byHash[h3]
	if c3.LinesAdded != 0 || c3.LinesDeleted != 0 {
		t.Errorf("c3 LinesAdded=%d LinesDeleted=%d, want 0/0", c3.LinesAdded, c3.LinesDeleted)
	}
	if len(c3.Files) != 0 {
		t.Errorf("c3 Files=%v, want empty for empty commit", c3.Files)
	}
	_ = repo
}

func TestReaderNumStatRename(t *testing.T) {
	dir := stage4InitRepo(t)
	runner := stage4Runner(t)

	stage4WriteFile(t, dir, "old name.txt", "content\n")
	h1 := stage4CommitAll(t, dir, "add old name", "GIT_AUTHOR_DATE=2026-12-01T10:00:00+07:00", "GIT_COMMITTER_DATE=2026-12-01T10:00:00+07:00")

	stage4Git(t, dir, "mv", "old name.txt", "new name.txt")
	stage4GitEnv(t, dir, []string{"GIT_AUTHOR_DATE=2026-12-02T10:00:00+07:00", "GIT_COMMITTER_DATE=2026-12-02T10:00:00+07:00"}, "commit", "-q", "--no-verify", "-m", "rename file")
	h2 := strings.TrimSpace(stage4Git(t, dir, "rev-parse", "HEAD"))

	_, commits, err := NewReader(runner, dir).ReadWithOptions(context.Background(), ReadOptions{NumStat: true})
	if err != nil {
		t.Fatalf("ReadWithOptions(NumStat) error = %v", err)
	}
	if len(commits) != 2 {
		t.Fatalf("len(commits) = %d, want 2", len(commits))
	}
	byHash := make(map[string]models.CommitRecord, len(commits))
	for i := range commits {
		byHash[commits[i].Hash] = commits[i]
	}
	c2 := byHash[h2]
	if c2.IsMerge {
		t.Error("c2 IsMerge = true, want false")
	}
	if c2.LinesAdded != 1 || c2.LinesDeleted != 1 {
		t.Errorf("c2 LinesAdded=%d LinesDeleted=%d, want 1/1 (rename = delete + add)", c2.LinesAdded, c2.LinesDeleted)
	}
	if len(c2.Files) != 2 {
		t.Errorf("c2 Files=%v, want 2 (D + A)", c2.Files)
	}
	if !stage4Contains(c2.Files, "old name.txt") || !stage4Contains(c2.Files, "new name.txt") {
		t.Errorf("c2 Files=%v, want old and new paths", c2.Files)
	}
	_ = h1
}

func TestReaderNumStatMerge(t *testing.T) {
	dir := stage4InitRepo(t)
	runner := stage4Runner(t)

	stage4WriteFile(t, dir, "base.txt", "base\n")
	stage4CommitAll(t, dir, "base", "GIT_AUTHOR_DATE=2026-12-01T10:00:00+07:00", "GIT_COMMITTER_DATE=2026-12-01T10:00:00+07:00")
	stage4Git(t, dir, "checkout", "-q", "-b", "side")
	stage4WriteFile(t, dir, "side.txt", "side\n")
	stage4CommitAll(t, dir, "side", "GIT_AUTHOR_DATE=2026-12-02T10:00:00+07:00", "GIT_COMMITTER_DATE=2026-12-02T10:00:00+07:00")
	stage4Git(t, dir, "checkout", "-q", "main")
	stage4WriteFile(t, dir, "main.txt", "main\n")
	stage4CommitAll(t, dir, "main work", "GIT_AUTHOR_DATE=2026-12-03T10:00:00+07:00", "GIT_COMMITTER_DATE=2026-12-03T10:00:00+07:00")
	stage4Git(t, dir, "merge", "-q", "--no-ff", "-m", "merge side", "side")
	hMerge := strings.TrimSpace(stage4Git(t, dir, "rev-parse", "HEAD"))

	_, commits, err := NewReader(runner, dir).ReadWithOptions(context.Background(), ReadOptions{NumStat: true})
	if err != nil {
		t.Fatalf("ReadWithOptions(NumStat) error = %v", err)
	}
	if len(commits) != 4 {
		t.Fatalf("len(commits) = %d, want 4", len(commits))
	}
	byHash := make(map[string]models.CommitRecord, len(commits))
	for i := range commits {
		byHash[commits[i].Hash] = commits[i]
	}
	merge := byHash[hMerge]
	if !merge.IsMerge {
		t.Error("merge IsMerge = false, want true")
	}
	if merge.LinesAdded != 0 || merge.LinesDeleted != 0 {
		t.Errorf("merge LinesAdded=%d LinesDeleted=%d, want 0/0", merge.LinesAdded, merge.LinesDeleted)
	}
	if len(merge.Files) != 0 {
		t.Errorf("merge Files=%v, want empty", merge.Files)
	}
}

func TestReaderNumStatPath(t *testing.T) {
	dir := stage4InitRepo(t)
	runner := stage4Runner(t)

	stage4WriteFile(t, dir, "a.txt", "a\n")
	h1 := stage4CommitAll(t, dir, "add a.txt", "GIT_AUTHOR_DATE=2026-12-01T10:00:00+07:00", "GIT_COMMITTER_DATE=2026-12-01T10:00:00+07:00")
	stage4WriteFile(t, dir, "b.txt", "b\n")
	h2 := stage4CommitAll(t, dir, "add b.txt", "GIT_AUTHOR_DATE=2026-12-02T10:00:00+07:00", "GIT_COMMITTER_DATE=2026-12-02T10:00:00+07:00")

	// Path a.txt: hanya commit yang menyentuh a.txt.
	repo, commits, err := NewReader(runner, dir).ReadWithOptions(context.Background(), ReadOptions{NumStat: true, Path: "a.txt"})
	if err != nil {
		t.Fatalf("ReadWithOptions(Path=a.txt) error = %v", err)
	}
	if len(commits) != 1 || commits[0].Hash != h1 {
		t.Errorf("Path=a.txt commits=%v, want only h1=%s", commits, h1)
	}

	// Path b.txt: hanya commit yang menyentuh b.txt.
	_, commitsB, err := NewReader(runner, dir).ReadWithOptions(context.Background(), ReadOptions{NumStat: true, Path: "b.txt"})
	if err != nil {
		t.Fatalf("ReadWithOptions(Path=b.txt) error = %v", err)
	}
	if len(commitsB) != 1 || commitsB[0].Hash != h2 {
		t.Errorf("Path=b.txt commits=%v, want only h2=%s", commitsB, h2)
	}

	// Path "*" dengan --literal-pathspecs: tidak ada file bernama "*", hasil kosong, bukan glob.
	_, commitsStar, err := NewReader(runner, dir).ReadWithOptions(context.Background(), ReadOptions{NumStat: true, Path: "*"})
	if err != nil {
		t.Fatalf("ReadWithOptions(Path=*) error = %v", err)
	}
	if len(commitsStar) != 0 {
		t.Errorf("Path=* commits=%v, want empty (literal pathspec)", commitsStar)
	}

	// Normalisasi backslash: nested/deep.txt dengan path backslash harus cocok.
	if err := os.MkdirAll(filepath.Join(dir, "nested"), 0o755); err != nil {
		t.Fatalf("MkdirAll(nested) error = %v", err)
	}
	stage4WriteFile(t, dir, "nested/deep.txt", "deep\n")
	stage4Git(t, dir, "add", "-A")
	stage4CommitAll(t, dir, "add nested", "GIT_AUTHOR_DATE=2026-12-03T10:00:00+07:00", "GIT_COMMITTER_DATE=2026-12-03T10:00:00+07:00")
	_, commitsNested, err := NewReader(runner, dir).ReadWithOptions(context.Background(), ReadOptions{NumStat: true, Path: "nested\\deep.txt"})
	if err != nil {
		t.Fatalf("ReadWithOptions(Path=nested\\\\deep.txt) error = %v", err)
	}
	if len(commitsNested) != 1 {
		t.Errorf("Path=nested\\deep.txt commits=%v, want 1", commitsNested)
	}
	_ = repo
}

func TestReaderNumStatParserMalformed(t *testing.T) {
	hash := strings.Repeat("a", 40)
	record := func(entry string) string {
		return "\x1e" + hash + "\x00" + entry + "\x00"
	}

	validCases := map[string]struct {
		entry     string
		wantFiles []string
		wantAdd   int
		wantDel   int
	}{
		"empty commit":    {entry: "", wantFiles: []string{}, wantAdd: 0, wantDel: 0},
		"normal text":     {entry: "1\t2\tpath.txt", wantFiles: []string{"path.txt"}, wantAdd: 1, wantDel: 2},
		"binary file":     {entry: "-\t-\tbin.dat", wantFiles: []string{"bin.dat"}, wantAdd: 0, wantDel: 0},
		"path with space": {entry: "3\t0\tfile with space.txt", wantFiles: []string{"file with space.txt"}, wantAdd: 3, wantDel: 0},
	}
	for name, tc := range validCases {
		t.Run(name, func(t *testing.T) {
			got, err := parseNumStatOutput(record(tc.entry))
			if err != nil {
				t.Fatalf("parseNumStatOutput() error = %v, want nil", err)
			}
			rec, ok := got[hash]
			if !ok {
				t.Fatalf("got[%s] missing, want commit record", hash)
			}
			if len(rec.Files) != len(tc.wantFiles) {
				t.Fatalf("Files = %v, want %v", rec.Files, tc.wantFiles)
			}
			for i, p := range tc.wantFiles {
				if rec.Files[i] != p {
					t.Errorf("Files[%d] = %q, want %q", i, rec.Files[i], p)
				}
			}
			if rec.LinesAdded != tc.wantAdd || rec.LinesDeleted != tc.wantDel {
				t.Errorf("LinesAdded=%d LinesDeleted=%d, want %d/%d", rec.LinesAdded, rec.LinesDeleted, tc.wantAdd, tc.wantDel)
			}
		})
	}

	malformedCases := map[string]string{
		"missing header marker":   "1\t1\ta.txt\x00",
		"invalid header hash":     "\x1enot-a-hash\x00",
		"entry wrong field count": record("1\t1"),
		"invalid added number":    record("abc\t1\ta.txt"),
		"invalid deleted number":  record("1\txyz\ta.txt"),
		"empty path":              record("1\t1\t"),
		"missing terminator":      "\x1e" + hash + "\x001\t1\ta.txt",
	}
	for name, raw := range malformedCases {
		t.Run(name, func(t *testing.T) {
			_, err := parseNumStatOutput(raw)
			if !errors.Is(err, ErrMalformedOutput) {
				t.Fatalf("parseNumStatOutput() error = %v, want ErrMalformedOutput", err)
			}
		})
	}
}

func TestReaderNumStatReadOnly(t *testing.T) {
	dir := stage4InitRepo(t)
	stage4WriteFile(t, dir, "tracked.txt", "one\n")
	stage4CommitAll(t, dir, "base", "GIT_AUTHOR_DATE=2026-12-01T10:00:00+07:00", "GIT_COMMITTER_DATE=2026-12-01T10:00:00+07:00")
	stage4WriteFile(t, dir, "tracked.txt", "two\n")
	stage4WriteFile(t, dir, "staged.txt", "staged\n")
	stage4Git(t, dir, "add", "staged.txt")
	stage4WriteFile(t, dir, "untracked.txt", "untracked\n")
	runner := stage4Runner(t)

	statusArgs := []string{
		"--no-pager", "--no-optional-locks", "-c", "core.fsmonitor=false",
		"status", "--porcelain=v2", "-z", "--branch", "--no-renames", "--untracked-files=normal",
	}
	beforeStatus := stage4Git(t, dir, statusArgs...)
	beforeHead := strings.TrimSpace(stage4Git(t, dir, "rev-parse", "HEAD"))
	indexPath := filepath.Join(dir, ".git", "index")
	beforeIndex, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatalf("ReadFile(index) error = %v", err)
	}

	repo, commits, err := NewReader(runner, dir).ReadWithOptions(context.Background(), ReadOptions{NumStat: true, Path: "tracked.txt"})
	if err != nil {
		t.Fatalf("ReadWithOptions(NumStat, Path) error = %v", err)
	}
	if !repo.IsDirty || len(commits) != 1 {
		t.Fatalf("repo.IsDirty=%v, len(commits)=%d", repo.IsDirty, len(commits))
	}

	afterStatus := stage4Git(t, dir, statusArgs...)
	afterHead := strings.TrimSpace(stage4Git(t, dir, "rev-parse", "HEAD"))
	afterIndex, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatalf("ReadFile(index) after error = %v", err)
	}
	if afterHead != beforeHead {
		t.Errorf("HEAD changed: before %q, after %q", beforeHead, afterHead)
	}
	if afterStatus != beforeStatus {
		t.Errorf("status changed:\nbefore %q\nafter  %q", beforeStatus, afterStatus)
	}
	if !bytes.Equal(beforeIndex, afterIndex) {
		t.Error(".git/index berubah setelah ReadWithOptions(NumStat, Path)")
	}
	_ = repo
	_ = commits
}
