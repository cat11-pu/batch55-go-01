package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-sys-07"
)

func newRuleSet(t *testing.T) *impl.SeccompRuleSet {
	t.Helper()
	return impl.NewSeccompRuleSet(impl.SeccompConfig{DefaultAction: impl.ActionAllow, MaxRules: 32})
}

func addRule(t *testing.T, s *impl.SeccompRuleSet, rule impl.SyscallRule) {
	t.Helper()
	if err := s.AddRule(rule); err != nil {
		t.Fatalf("add rule nr=%d: %v", rule.Nr, err)
	}
}

func denyWriteRule() impl.SyscallRule {
	return impl.SyscallRule{
		Arch:    impl.ArchX8664,
		Bitness: 64,
		Nr:      59,
		Args:    []impl.ArgRule{{Index: 0, Mask: 0xffffffff, Value: 1}},
		Action:  impl.ActionErrno,
		Errno:   13,
	}
}

func x8664Proc(nr int, arg0 uint64) impl.ProcContext {
	proc := impl.ProcContext{Arch: impl.ArchX8664, Bitness: 64, Nr: nr}
	proc.Args[0] = arg0
	return proc
}

func TestAddRuleAcceptsValidRule(t *testing.T) {
	s := newRuleSet(t)
	addRule(t, s, denyWriteRule())
	if got := s.Count(); got != 1 {
		t.Fatalf("count = %d, want 1", got)
	}
	rules := s.Rules()
	if len(rules) != 1 || rules[0].Nr != 59 || rules[0].Errno != 13 {
		t.Fatalf("rules = %+v", rules)
	}
}

func TestAddRuleRejectsInvalidArch(t *testing.T) {
	s := newRuleSet(t)
	rule := denyWriteRule()
	rule.Arch = impl.Arch("sparc")
	if err := s.AddRule(rule); !errors.Is(err, impl.ErrInvalidArch) {
		t.Fatalf("want ErrInvalidArch, got %v", err)
	}
}

func TestAddRuleRejectsBadArgIndex(t *testing.T) {
	s := newRuleSet(t)
	rule := denyWriteRule()
	rule.Args = []impl.ArgRule{{Index: 6, Mask: 1, Value: 1}}
	if err := s.AddRule(rule); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestAddRuleRejectsErrnoWithoutCode(t *testing.T) {
	s := newRuleSet(t)
	rule := denyWriteRule()
	rule.Errno = 0
	if err := s.AddRule(rule); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestMatchReturnsErrnoOnArgMatch(t *testing.T) {
	s := newRuleSet(t)
	addRule(t, s, denyWriteRule())
	verdict, err := s.Match(x8664Proc(59, 1))
	if err != nil {
		t.Fatalf("match: %v", err)
	}
	if verdict.Action != impl.ActionErrno || verdict.Errno != 13 {
		t.Fatalf("verdict = %+v, want errno 13", verdict)
	}
	if got := s.Stats().Errnos; got != 1 {
		t.Fatalf("errnos = %d, want 1", got)
	}
}

func TestMatchSkipsWhenArgDiffers(t *testing.T) {
	s := newRuleSet(t)
	addRule(t, s, denyWriteRule())
	verdict, err := s.Match(x8664Proc(59, 2))
	if err != nil {
		t.Fatalf("match: %v", err)
	}
	if verdict.Action != impl.ActionAllow || verdict.Errno != 0 {
		t.Fatalf("verdict = %+v, want allow", verdict)
	}
}

func TestMatchReturnsDefaultAllow(t *testing.T) {
	s := newRuleSet(t)
	verdict, err := s.Match(x8664Proc(1, 0))
	if err != nil {
		t.Fatalf("match: %v", err)
	}
	if verdict.Action != impl.ActionAllow {
		t.Fatalf("verdict = %+v, want allow", verdict)
	}
	if got := s.Stats().Allows; got != 1 {
		t.Fatalf("allows = %d, want 1", got)
	}
}

func TestMatchStrongestKillOverErrno(t *testing.T) {
	s := newRuleSet(t)
	deny := denyWriteRule()
	addRule(t, s, deny)
	kill := deny
	kill.Action = impl.ActionKill
	kill.Errno = 0
	addRule(t, s, kill)
	verdict, err := s.Match(x8664Proc(59, 1))
	if err != nil {
		t.Fatalf("match: %v", err)
	}
	if verdict.Action != impl.ActionKill || verdict.Errno != 0 {
		t.Fatalf("verdict = %+v, want kill with errno 0", verdict)
	}
	if got := s.Stats().Kills; got != 1 {
		t.Fatalf("kills = %d, want 1", got)
	}
}

func TestMergeUnionsRules(t *testing.T) {
	first := newRuleSet(t)
	addRule(t, first, denyWriteRule())
	second := newRuleSet(t)
	openat := impl.SyscallRule{Arch: impl.ArchX8664, Bitness: 64, Nr: 257, Action: impl.ActionLog}
	addRule(t, second, openat)
	if err := first.Merge(second); err != nil {
		t.Fatalf("merge: %v", err)
	}
	if got := first.Count(); got != 2 {
		t.Fatalf("count = %d, want 2", got)
	}
	if got := second.Count(); got != 1 {
		t.Fatalf("source count = %d, want 1", got)
	}
}

func TestMergeIsIdempotent(t *testing.T) {
	first := newRuleSet(t)
	addRule(t, first, denyWriteRule())
	second := newRuleSet(t)
	addRule(t, second, denyWriteRule())
	if err := first.Merge(second); err != nil {
		t.Fatalf("first merge: %v", err)
	}
	if err := first.Merge(second); err != nil {
		t.Fatalf("second merge: %v", err)
	}
	if got := first.Count(); got != 1 {
		t.Fatalf("count = %d, want 1", got)
	}
}

func TestSetDefaultChangesFallback(t *testing.T) {
	s := newRuleSet(t)
	if err := s.SetDefault(impl.ActionLog); err != nil {
		t.Fatalf("set default: %v", err)
	}
	if got := s.DefaultAction(); got != impl.ActionLog {
		t.Fatalf("default = %d, want log", got)
	}
	verdict, err := s.Match(x8664Proc(1, 0))
	if err != nil {
		t.Fatalf("match: %v", err)
	}
	if verdict.Action != impl.ActionLog {
		t.Fatalf("verdict = %+v, want log", verdict)
	}
	if got := s.Stats().Logs; got != 1 {
		t.Fatalf("logs = %d, want 1", got)
	}
}

func TestSetDefaultRejectsErrno(t *testing.T) {
	s := newRuleSet(t)
	if err := s.SetDefault(impl.ActionErrno); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestStatsCountsActions(t *testing.T) {
	s := newRuleSet(t)
	addRule(t, s, denyWriteRule())
	if _, err := s.Match(x8664Proc(59, 1)); err != nil {
		t.Fatalf("match errno: %v", err)
	}
	if _, err := s.Match(x8664Proc(1, 0)); err != nil {
		t.Fatalf("match allow: %v", err)
	}
	stats := s.Stats()
	if stats.Evaluations != 2 || stats.Errnos != 1 || stats.Allows != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	s := newRuleSet(t)
	addRule(t, s, denyWriteRule())
	if err := s.SetDefault(impl.ActionLog); err != nil {
		t.Fatalf("set default: %v", err)
	}
	state, err := s.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if state.Version != 1 {
		t.Fatalf("version = %d, want 1", state.Version)
	}
	restored := newRuleSet(t)
	if err := restored.Restore(state); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.Count(); got != 1 {
		t.Fatalf("restored count = %d, want 1", got)
	}
	if got := restored.DefaultAction(); got != impl.ActionLog {
		t.Fatalf("restored default = %d, want log", got)
	}
	verdict, err := restored.Match(x8664Proc(59, 1))
	if err != nil || verdict.Action != impl.ActionErrno || verdict.Errno != 13 {
		t.Fatalf("restored match = %+v/%v", verdict, err)
	}
}

func TestRuleLimit(t *testing.T) {
	s := impl.NewSeccompRuleSet(impl.SeccompConfig{DefaultAction: impl.ActionAllow, MaxRules: 1})
	addRule(t, s, denyWriteRule())
	second := impl.SyscallRule{Arch: impl.ArchX8664, Bitness: 64, Nr: 257, Action: impl.ActionLog}
	if err := s.AddRule(second); !errors.Is(err, impl.ErrRuleLimit) {
		t.Fatalf("want ErrRuleLimit, got %v", err)
	}
}
