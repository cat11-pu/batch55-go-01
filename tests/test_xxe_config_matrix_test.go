package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-vuln-08"
)

func equalNames(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range want {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestResolveInheritsProfile(t *testing.T) {
	p := impl.NewMatrix(impl.Profile{Doctype: true, ParameterEntities: true, URIResolver: true})
	got, err := p.Resolve(impl.Config{})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	want := impl.Config{
		Doctype:           impl.ExplicitOn,
		ExternalEntities:  impl.ExplicitOff,
		ParameterEntities: impl.ExplicitOn,
		XInclude:          impl.ExplicitOff,
		URIResolver:       impl.ExplicitOn,
	}
	if got != want {
		t.Fatalf("want %+v, got %+v", want, got)
	}
}

func TestResolveExplicitOn(t *testing.T) {
	p := impl.NewMatrix(impl.Profile{})
	got, err := p.Resolve(impl.Config{Doctype: impl.ExplicitOn})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if got.Doctype != impl.ExplicitOn {
		t.Fatalf("want doctype on, got %v", got.Doctype)
	}
	if got.XInclude != impl.ExplicitOff || got.URIResolver != impl.ExplicitOff {
		t.Fatalf("other switches must stay off: %+v", got)
	}
}

func TestResolveExplicitOffWhenDefaultOff(t *testing.T) {
	p := impl.NewMatrix(impl.Profile{})
	got, err := p.Resolve(impl.Config{
		Doctype:           impl.ExplicitOff,
		ExternalEntities:  impl.ExplicitOff,
		ParameterEntities: impl.ExplicitOff,
		XInclude:          impl.ExplicitOff,
		URIResolver:       impl.ExplicitOff,
	})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if got != (impl.Config{
		Doctype:           impl.ExplicitOff,
		ExternalEntities:  impl.ExplicitOff,
		ParameterEntities: impl.ExplicitOff,
		XInclude:          impl.ExplicitOff,
		URIResolver:       impl.ExplicitOff,
	}) {
		t.Fatalf("unexpected resolved config: %+v", got)
	}
}

func TestResolveRejectsInvalidSetting(t *testing.T) {
	p := impl.NewMatrix(impl.Profile{})
	if _, err := p.Resolve(impl.Config{Doctype: impl.Setting(9)}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestExplainLexicographicOrder(t *testing.T) {
	p := impl.NewMatrix(impl.Profile{Doctype: true})
	got := p.Explain(impl.Config{})
	want := []string{
		"doctype=on(default)",
		"externalEntities=off(default)",
		"parameterEntities=off(default)",
		"uriResolver=off(default)",
		"xinclude=off(default)",
	}
	if !equalNames(got, want) {
		t.Fatalf("want %v, got %v", want, got)
	}
}

func TestExplainMarksExplicit(t *testing.T) {
	p := impl.NewMatrix(impl.Profile{})
	got := p.Explain(impl.Config{URIResolver: impl.ExplicitOn})
	found := false
	for _, line := range got {
		if line == "uriResolver=on(explicit)" {
			found = true
		}
	}
	if !found {
		t.Fatalf("want uriResolver=on(explicit) in %v", got)
	}
}

func TestRiskDoctypeOnly(t *testing.T) {
	p := impl.NewMatrix(impl.Profile{Doctype: true})
	if level := p.Risk(impl.Config{}); level != 1 {
		t.Fatalf("want level 1, got %d", level)
	}
}

func TestRiskDoctypePlusExternal(t *testing.T) {
	p := impl.NewMatrix(impl.Profile{})
	cfg := impl.Config{Doctype: impl.ExplicitOn, ExternalEntities: impl.ExplicitOn}
	if level := p.Risk(cfg); level != 3 {
		t.Fatalf("want level 3, got %d", level)
	}
}

func TestRiskCapsAtFour(t *testing.T) {
	p := impl.NewMatrix(impl.Profile{})
	cfg := impl.Config{
		Doctype:           impl.ExplicitOn,
		ExternalEntities:  impl.ExplicitOn,
		ParameterEntities: impl.ExplicitOn,
	}
	if level := p.Risk(cfg); level != 4 {
		t.Fatalf("want level 4 after cap, got %d", level)
	}
}

func TestRiskExternalAndParameter(t *testing.T) {
	p := impl.NewMatrix(impl.Profile{})
	cfg := impl.Config{ExternalEntities: impl.ExplicitOn, ParameterEntities: impl.ExplicitOn}
	if level := p.Risk(cfg); level != 2 {
		t.Fatalf("want level 2, got %d", level)
	}
	if level := p.Risk(impl.Config{ExternalEntities: impl.ExplicitOn}); level != 0 {
		t.Fatalf("external entities alone must stay at 0, got %d", level)
	}
}

func TestAssessMatchesRisk(t *testing.T) {
	p := impl.NewMatrix(impl.Profile{Doctype: true})
	report, err := p.Assess(impl.Config{})
	if err != nil {
		t.Fatalf("assess: %v", err)
	}
	if report.Level != 1 {
		t.Fatalf("want level 1, got %d", report.Level)
	}
	if !equalNames(report.Reasons, []string{"doctype"}) {
		t.Fatalf("want reasons [doctype], got %v", report.Reasons)
	}
	if report.Effective.Doctype != impl.ExplicitOn {
		t.Fatalf("want effective doctype on, got %v", report.Effective.Doctype)
	}
}

func TestDiffReportsChangedSwitches(t *testing.T) {
	p := impl.NewMatrix(impl.Profile{})
	a := impl.Config{}
	b := impl.Config{Doctype: impl.ExplicitOn, XInclude: impl.ExplicitOff}
	if got := p.Diff(a, b); !equalNames(got, []string{"doctype"}) {
		t.Fatalf("want [doctype], got %v", got)
	}
}

func TestRemediateSingleSwitch(t *testing.T) {
	p := impl.NewMatrix(impl.Profile{})
	got, err := p.Remediate(impl.Config{Doctype: impl.ExplicitOn})
	if err != nil {
		t.Fatalf("remediate: %v", err)
	}
	if !equalNames(got, []string{"doctype"}) {
		t.Fatalf("want [doctype], got %v", got)
	}
}

func TestRemediateAllOffIsEmptyAndStable(t *testing.T) {
	p := impl.NewMatrix(impl.Profile{})
	for i := 0; i < 3; i++ {
		got, err := p.Remediate(impl.Config{})
		if err != nil {
			t.Fatalf("remediate: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("want empty remediation, got %v", got)
		}
	}
}

func TestSnapshotRestoreAndStats(t *testing.T) {
	p := impl.NewMatrix(impl.Profile{Doctype: true})
	snap, err := p.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Version != 1 || !snap.Profile.Doctype {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
	if err := p.Restore(impl.MatrixState{Version: 2}); !errors.Is(err, impl.ErrStateMismatch) {
		t.Fatalf("want ErrStateMismatch, got %v", err)
	}
	if err := p.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if _, err := p.Assess(impl.Config{}); err != nil {
		t.Fatalf("assess after restore: %v", err)
	}
	if level := p.Risk(impl.Config{}); level != 1 {
		t.Fatalf("want level 1 after restore, got %d", level)
	}
	if st := p.Stats(); st.Assessments != 2 {
		t.Fatalf("want two assessments, got %d", st.Assessments)
	}
}
