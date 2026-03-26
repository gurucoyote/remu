package app

import "testing"

func TestResolveSessionArgPrefersExplicitArg(t *testing.T) {
	t.Setenv("PTYSHARE_SESSION", "current")

	got, err := resolveSessionArg([]string{"explicit"})
	if err != nil {
		t.Fatalf("resolve explicit arg: %v", err)
	}
	if got != "explicit" {
		t.Fatalf("resolve explicit arg = %q, want explicit", got)
	}
}

func TestResolveSessionArgFallsBackToCurrentSession(t *testing.T) {
	t.Setenv("PTYSHARE_SESSION", "current")

	got, err := resolveSessionArg(nil)
	if err != nil {
		t.Fatalf("resolve current session: %v", err)
	}
	if got != "current" {
		t.Fatalf("resolve current session = %q, want current", got)
	}
}

func TestResolveSessionArgErrorsWithoutArgOrEnv(t *testing.T) {
	t.Setenv("PTYSHARE_SESSION", "")

	if _, err := resolveSessionArg(nil); err == nil {
		t.Fatal("expected error without explicit session or PTYSHARE_SESSION")
	}
}
