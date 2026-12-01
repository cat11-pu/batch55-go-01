package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-sys-02"
)

func newPolicy(t *testing.T, maxRules int) *impl.AppArmorPathPolicy {
	t.Helper()
	if maxRules == 0 {
		maxRules = 32
	}
	return impl.NewAppArmorPathPolicy(impl.PolicyConfig{MaxRulesPerProfile: maxRules})
}

func loadProfile(t *testing.T, p *impl.AppArmorPathPolicy, name string) {
	t.Helper()
	if err := p.LoadProfile(name); err != nil {
		t.Fatalf("load profile %q: %v", name, err)
	}
}

func appendRule(t *testing.T, p *impl.AppArmorPathPolicy, profile, line string) {
	t.Helper()
	if err := p.AppendRule(profile, line); err != nil {
		t.Fatalf("append rule %q: %v", line, err)
	}
}

func TestLoadProfileAndDuplicate(t *testing.T) {
	p := newPolicy(t, 0)
	loadProfile(t, p, "web")
	if !p.IsLoaded("web") {
		t.Fatal("profile should be loaded")
	}
	if got := p.Profiles(); got != 1 {
		t.Fatalf("profiles = %d, want 1", got)
	}
	if err := p.LoadProfile("web"); !errors.Is(err, impl.ErrDuplicateProfile) {
		t.Fatalf("duplicate: want ErrDuplicateProfile, got %v", err)
	}
	if err := p.UnloadProfile("web"); err != nil {
		t.Fatalf("unload: %v", err)
	}
	if p.IsLoaded("web") {
		t.Fatal("profile should be unloaded")
	}
	if err := p.UnloadProfile("web"); !errors.Is(err, impl.ErrUnknownProfile) {
		t.Fatalf("unload twice: want ErrUnknownProfile, got %v", err)
	}
}

func TestLoadProfileRejectsEmptyName(t *testing.T) {
	p := newPolicy(t, 0)
	if err := p.LoadProfile(""); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestAppendRuleRejectsUnknownProfile(t *testing.T) {
	p := newPolicy(t, 0)
	if err := p.AppendRule("nope", "allow /etc/hosts r"); !errors.Is(err, impl.ErrUnknownProfile) {
		t.Fatalf("want ErrUnknownProfile, got %v", err)
	}
}

func TestAppendRuleParsesPermissions(t *testing.T) {
	p := newPolicy(t, 0)
	loadProfile(t, p, "web")
	appendRule(t, p, "web", "allow /etc/** r")
	appendRule(t, p, "web", "allow /srv/* rw")
	if got := p.Rules("web"); got != 2 {
		t.Fatalf("rules = %d, want 2", got)
	}
	if got := p.Stats().Rules; got != 2 {
		t.Fatalf("stats rules = %d, want 2", got)
	}
}

func TestAppendRuleRejectsSyntax(t *testing.T) {
	p := newPolicy(t, 0)
	loadProfile(t, p, "web")
	bad := []string{
		"permit /etc r",
		"allow etc r",
		"allow /etc q",
		"deny /etc r ix",
		"allow /etc r px ->",
	}
	for _, line := range bad {
		if err := p.AppendRule("web", line); !errors.Is(err, impl.ErrRuleSyntax) {
			t.Fatalf("line %q: want ErrRuleSyntax, got %v", line, err)
		}
	}
	if got := p.Rules("web"); got != 0 {
		t.Fatalf("rules = %d, want 0", got)
	}
	if got := p.Stats().SyntaxErrors; got != len(bad) {
		t.Fatalf("syntax errors = %d, want %d", got, len(bad))
	}
}

func TestAppendRuleEnforcesRuleLimit(t *testing.T) {
	p := newPolicy(t, 1)
	loadProfile(t, p, "web")
	appendRule(t, p, "web", "allow /etc/hosts r")
	if err := p.AppendRule("web", "allow /srv/* r"); !errors.Is(err, impl.ErrRuleLimit) {
		t.Fatalf("want ErrRuleLimit, got %v", err)
	}
}

func TestAccessExactAndGlobMatch(t *testing.T) {
	p := newPolicy(t, 0)
	loadProfile(t, p, "web")
	appendRule(t, p, "web", "allow /etc/hosts r")
	appendRule(t, p, "web", "allow /srv/* r")
	dec, err := p.Access("web", "/etc/hosts", 'r')
	if err != nil {
		t.Fatalf("access exact: %v", err)
	}
	if !dec.Allowed || dec.RuleIndex != 0 || dec.Reason != "allow" {
		t.Fatalf("exact decision = %+v", dec)
	}
	dec, err = p.Access("web", "/srv/app.conf", 'r')
	if err != nil {
		t.Fatalf("access glob: %v", err)
	}
	if !dec.Allowed || dec.RuleIndex != 1 {
		t.Fatalf("glob decision = %+v", dec)
	}
	if dec, err = p.Access("web", "/srv/a/b", 'r'); err != nil || dec.Allowed {
		t.Fatalf("deep path decision = %+v err=%v, want denied", dec, err)
	}
}

func TestAccessDeniesWithoutRule(t *testing.T) {
	p := newPolicy(t, 0)
	loadProfile(t, p, "web")
	appendRule(t, p, "web", "allow /etc/hosts r")
	dec, err := p.Access("web", "/etc/passwd", 'r')
	if err != nil {
		t.Fatalf("access: %v", err)
	}
	if dec.Allowed || dec.Reason != "no_match" {
		t.Fatalf("decision = %+v, want denied with no_match", dec)
	}
}

func TestAccessDeniesMissingPerm(t *testing.T) {
	p := newPolicy(t, 0)
	loadProfile(t, p, "web")
	appendRule(t, p, "web", "allow /etc/hosts r")
	dec, err := p.Access("web", "/etc/hosts", 'w')
	if err != nil {
		t.Fatalf("access: %v", err)
	}
	if dec.Allowed || dec.Reason != "missing_perm" {
		t.Fatalf("decision = %+v, want denied with missing_perm", dec)
	}
}

func TestAccessDenyRuleRejects(t *testing.T) {
	p := newPolicy(t, 0)
	loadProfile(t, p, "web")
	appendRule(t, p, "web", "deny /run/secret r")
	dec, err := p.Access("web", "/run/secret", 'r')
	if err != nil {
		t.Fatalf("access: %v", err)
	}
	if dec.Allowed || dec.Action != impl.ActionDeny || dec.Reason != "deny" {
		t.Fatalf("decision = %+v, want deny", dec)
	}
	if dec.RuleIndex != 0 {
		t.Fatalf("rule index = %d, want 0", dec.RuleIndex)
	}
}

func TestAccessMostSpecificAllowWins(t *testing.T) {
	p := newPolicy(t, 0)
	loadProfile(t, p, "web")
	appendRule(t, p, "web", "allow /etc/* r")
	appendRule(t, p, "web", "allow /etc/hosts r")
	dec, err := p.Access("web", "/etc/hosts", 'r')
	if err != nil {
		t.Fatalf("access: %v", err)
	}
	if !dec.Allowed || dec.RuleIndex != 1 {
		t.Fatalf("decision = %+v, want allow by rule 1", dec)
	}
}

func TestAccessLastRuleWinsOnTie(t *testing.T) {
	p := newPolicy(t, 0)
	loadProfile(t, p, "web")
	appendRule(t, p, "web", "allow /srv/* r")
	appendRule(t, p, "web", "allow /srv/* r")
	dec, err := p.Access("web", "/srv/x", 'r')
	if err != nil {
		t.Fatalf("access: %v", err)
	}
	if !dec.Allowed || dec.RuleIndex != 1 {
		t.Fatalf("decision = %+v, want allow by rule 1", dec)
	}
}

func TestAccessIxKeepsProfile(t *testing.T) {
	p := newPolicy(t, 0)
	loadProfile(t, p, "web")
	appendRule(t, p, "web", "allow /usr/bin/foo x ix")
	dec, err := p.Access("web", "/usr/bin/foo", 'x')
	if err != nil {
		t.Fatalf("access: %v", err)
	}
	if !dec.Allowed || dec.Transition != impl.TransitionInherit || dec.Target != "" {
		t.Fatalf("decision = %+v, want ix without target", dec)
	}
}

func TestAccessPxTransitionsWhenTargetLoaded(t *testing.T) {
	p := newPolicy(t, 0)
	loadProfile(t, p, "web")
	loadProfile(t, p, "child")
	appendRule(t, p, "web", "allow /usr/bin/bar x px -> child")
	dec, err := p.Access("web", "/usr/bin/bar", 'x')
	if err != nil {
		t.Fatalf("access: %v", err)
	}
	if !dec.Allowed || dec.Transition != impl.TransitionProfile || dec.Target != "child" {
		t.Fatalf("decision = %+v, want px to child", dec)
	}
	if got := p.Stats().Transitions; got != 1 {
		t.Fatalf("transitions = %d, want 1", got)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	p := newPolicy(t, 0)
	loadProfile(t, p, "web")
	appendRule(t, p, "web", "allow /etc/hosts r")
	snap, err := p.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	restored := newPolicy(t, 0)
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if !restored.IsLoaded("web") || restored.Rules("web") != 1 {
		t.Fatalf("restored profile missing: profiles=%d rules=%d", restored.Profiles(), restored.Rules("web"))
	}
	dec, err := restored.Access("web", "/etc/hosts", 'r')
	if err != nil || !dec.Allowed {
		t.Fatalf("access after restore = %+v err=%v", dec, err)
	}
	if err := restored.Restore(impl.PolicyState{Version: 99}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("bad version: want ErrInvalidInput, got %v", err)
	}
}
