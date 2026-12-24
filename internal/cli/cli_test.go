package cli

import "testing"

func TestRunHelp(t *testing.T) {
	if code := Run([]string{"help"}); code != 0 {
		t.Fatalf("expected exit code 0, got %d", code)
	}
}

func TestRunUnknownCommand(t *testing.T) {
	if code := Run([]string{"unknown"}); code != 1 {
		t.Fatalf("expected exit code 1, got %d", code)
	}
}