package task

import (
	"errors"
	"strings"
	"testing"

	impl "gsb/batch55-go-vuln-06"
)

func mustScreen(t *testing.T, p impl.Policy) *impl.ArgvScreen {
	t.Helper()
	s := impl.NewScreen(p)
	if err := s.RegisterCommand("git", impl.Spec{}); err != nil {
		t.Fatalf("register git: %v", err)
	}
	return s
}

func TestRegisterCommandAndAllowed(t *testing.T) {
	s := mustScreen(t, impl.Policy{})
	if !s.Allowed("git") {
		t.Fatal("git was registered and must be allowed")
	}
	if s.Allowed("curl") {
		t.Fatal("unregistered curl must not be allowed")
	}
}

func TestRegisterCommandRejectsDuplicate(t *testing.T) {
	s := mustScreen(t, impl.Policy{})
	if err := s.RegisterCommand("git", impl.Spec{}); !errors.Is(err, impl.ErrDuplicateCommand) {
		t.Fatalf("want ErrDuplicateCommand, got %v", err)
	}
}

func TestRegisterCommandRejectsInvalidName(t *testing.T) {
	s := impl.NewScreen(impl.Policy{})
	if err := s.RegisterCommand("", impl.Spec{}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput for empty name, got %v", err)
	}
	if err := s.RegisterCommand("a/b", impl.Spec{}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput for name with slash, got %v", err)
	}
}

func TestLimitsDefaults(t *testing.T) {
	s := impl.NewScreen(impl.Policy{})
	maxArgs, maxLen := s.Limits()
	if maxArgs != 32 || maxLen != 1024 {
		t.Fatalf("want 32/1024, got %d/%d", maxArgs, maxLen)
	}
}

func TestLimitsFromPolicy(t *testing.T) {
	s := impl.NewScreen(impl.Policy{MaxArgs: 5, MaxArgLen: 64})
	maxArgs, maxLen := s.Limits()
	if maxArgs != 5 || maxLen != 64 {
		t.Fatalf("want 5/64, got %d/%d", maxArgs, maxLen)
	}
}

func TestCheckHappyPath(t *testing.T) {
	s := mustScreen(t, impl.Policy{})
	v, err := s.Check([]string{"git", "status", "--short"})
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	if v.Normalized != "git" || v.Index != -1 {
		t.Fatalf("want git/-1, got %q/%d", v.Normalized, v.Index)
	}
}

func TestCheckRejectsEmptyArgv(t *testing.T) {
	s := mustScreen(t, impl.Policy{})
	if _, err := s.Check(nil); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput for empty argv, got %v", err)
	}
}

func TestCheckRejectsEmptyExecutable(t *testing.T) {
	s := mustScreen(t, impl.Policy{})
	v, err := s.Check([]string{"", "status"})
	if !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
	if v.Index != 0 {
		t.Fatalf("want index 0, got %d", v.Index)
	}
}

func TestCheckRejectsUnknownCommand(t *testing.T) {
	s := mustScreen(t, impl.Policy{})
	v, err := s.Check([]string{"curl", "-s", "https://a.example"})
	if !errors.Is(err, impl.ErrCommandNotAllowed) {
		t.Fatalf("want ErrCommandNotAllowed, got %v", err)
	}
	if v.Normalized != "curl" {
		t.Fatalf("want curl, got %q", v.Normalized)
	}
}

func TestCheckArgCountQuota(t *testing.T) {
	s := mustScreen(t, impl.Policy{MaxArgs: 2})
	v, err := s.Check([]string{"git", "a", "b", "c"})
	if !errors.Is(err, impl.ErrArgQuota) {
		t.Fatalf("want ErrArgQuota, got %v", err)
	}
	if v.Index != 3 {
		t.Fatalf("want index 3, got %d", v.Index)
	}
}

func TestCheckArgLengthQuota(t *testing.T) {
	s := mustScreen(t, impl.Policy{MaxArgLen: 16})
	v, err := s.Check([]string{"git", strings.Repeat("a", 17)})
	if !errors.Is(err, impl.ErrArgQuota) {
		t.Fatalf("want ErrArgQuota, got %v", err)
	}
	if v.Index != 1 {
		t.Fatalf("want index 1, got %d", v.Index)
	}
}

func TestCheckPerCommandMaxArgs(t *testing.T) {
	s := impl.NewScreen(impl.Policy{})
	if err := s.RegisterCommand("git", impl.Spec{MaxArgs: 1}); err != nil {
		t.Fatalf("register: %v", err)
	}
	v, err := s.Check([]string{"git", "a", "b"})
	if !errors.Is(err, impl.ErrArgQuota) {
		t.Fatalf("want ErrArgQuota, got %v", err)
	}
	if v.Index != 2 {
		t.Fatalf("want index 2, got %d", v.Index)
	}
}

func TestNeedsShellSafeArgs(t *testing.T) {
	s := mustScreen(t, impl.Policy{})
	if s.NeedsShell([]string{"git", "status", "--short"}) {
		t.Fatal("plain argv must not need a shell")
	}
}

func TestNeedsShellQuotingArg(t *testing.T) {
	s := mustScreen(t, impl.Policy{})
	if !s.NeedsShell([]string{"git", "log", "--grep=a b"}) {
		t.Fatal("argv with a space must need a shell")
	}
	if s.NeedsShell([]string{"git", "log"}) {
		t.Fatal("argv without quoting must not need a shell")
	}
}

func TestSnapshotRestoreAndStats(t *testing.T) {
	s := mustScreen(t, impl.Policy{})
	snap, err := s.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Version != 1 || len(snap.Commands) != 1 || snap.Commands[0].Name != "git" {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
	if err := s.RegisterCommand("tar", impl.Spec{}); err != nil {
		t.Fatalf("register tar: %v", err)
	}
	if err := s.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if s.Allowed("tar") {
		t.Fatal("tar must be gone after restore")
	}
	if _, err := s.Check([]string{"git", "status"}); err != nil {
		t.Fatalf("check after restore: %v", err)
	}
	if _, err := s.Check([]string{"curl"}); !errors.Is(err, impl.ErrCommandNotAllowed) {
		t.Fatalf("want ErrCommandNotAllowed, got %v", err)
	}
	st := s.Stats()
	if st.Checks != 2 || st.Allowed != 1 || st.Denied != 1 {
		t.Fatalf("unexpected stats: %+v", st)
	}
}
