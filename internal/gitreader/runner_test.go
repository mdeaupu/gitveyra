package gitreader

import (
	"os"
	"runtime"
	"strings"
	"testing"
)

func TestNewRunnerSanitizesEnvironment(t *testing.T) {
	t.Setenv("GIT_DIR", `C:\override\gitdir`)
	t.Setenv("GIT_WORK_TREE", `C:\override\worktree`)
	t.Setenv("GIT_OBJECT_DIRECTORY", `C:\override\objects`)
	t.Setenv("GIT_TERMINAL_PROMPT", "1")
	t.Setenv("GIT_OPTIONAL_LOCKS", "1")

	runner, err := NewRunner()
	if err != nil {
		t.Fatalf("NewRunner() error = %v", err)
	}
	if runner.executable == "" {
		t.Fatal("runner.executable is empty")
	}
	if runner.timeout <= 0 {
		t.Fatalf("runner.timeout = %v, want positive duration", runner.timeout)
	}

	gitVars := map[string]string{}
	hasPath := false
	hasSystemRoot := false
	for _, entry := range runner.environment {
		name, value, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		upper := strings.ToUpper(name)
		if strings.HasPrefix(upper, "GIT_") {
			gitVars[upper] = value
		}
		if upper == "PATH" && value != "" {
			hasPath = true
		}
		if upper == "SYSTEMROOT" && value != "" {
			hasSystemRoot = true
		}
	}

	if len(gitVars) != 2 {
		t.Fatalf("GIT_* variables = %v, want exactly GIT_TERMINAL_PROMPT and GIT_OPTIONAL_LOCKS", gitVars)
	}
	if got := gitVars["GIT_TERMINAL_PROMPT"]; got != "0" {
		t.Errorf("GIT_TERMINAL_PROMPT = %q, want %q", got, "0")
	}
	if got := gitVars["GIT_OPTIONAL_LOCKS"]; got != "0" {
		t.Errorf("GIT_OPTIONAL_LOCKS = %q, want %q", got, "0")
	}
	if !hasPath || os.Getenv("PATH") == "" {
		t.Error("PATH must be preserved in runner environment")
	}
	if runtime.GOOS == "windows" && (!hasSystemRoot || os.Getenv("SYSTEMROOT") == "") {
		t.Error("SYSTEMROOT must be preserved in runner environment on Windows")
	}
}
