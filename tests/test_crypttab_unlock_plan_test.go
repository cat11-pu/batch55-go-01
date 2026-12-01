package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch55-go-sys-30"
)

func mustAdd(t *testing.T, p *impl.CrypttabPlan, entry impl.Entry) {
	t.Helper()
	if err := p.Add(entry); err != nil {
		t.Fatalf("add %q: %v", entry.Name, err)
	}
}

func TestAddRejectsInvalidEntry(t *testing.T) {
	p := impl.NewCrypttabPlan()
	if err := p.Add(impl.Entry{Name: "", Device: "/dev/sda1"}); !errors.Is(err, impl.ErrInvalidEntry) {
		t.Fatalf("empty name: want ErrInvalidEntry, got %v", err)
	}
	if err := p.Add(impl.Entry{Name: "data", Device: ""}); !errors.Is(err, impl.ErrInvalidEntry) {
		t.Fatalf("empty device: want ErrInvalidEntry, got %v", err)
	}
	mustAdd(t, p, impl.Entry{Name: "data", Device: "/dev/sda1"})
	if got := len(p.Entries()); got != 1 {
		t.Fatalf("entries = %d, want 1", got)
	}
}

func TestAddRejectsDuplicateName(t *testing.T) {
	p := impl.NewCrypttabPlan()
	mustAdd(t, p, impl.Entry{Name: "data", Device: "/dev/sda1"})
	if err := p.Add(impl.Entry{Name: "data", Device: "/dev/sdb1"}); !errors.Is(err, impl.ErrDuplicateVolume) {
		t.Fatalf("duplicate: want ErrDuplicateVolume, got %v", err)
	}
	entries := p.Entries()
	if len(entries) != 1 || entries[0].Device != "/dev/sda1" {
		t.Fatalf("entries = %+v", entries)
	}
}

func TestValidateParsesOptions(t *testing.T) {
	p := impl.NewCrypttabPlan()
	mustAdd(t, p, impl.Entry{
		Name:    "data",
		Device:  "/dev/sda1",
		KeyFile: "/etc/keys/data.key",
		Options: []string{"luks", "discard", "readonly", "keyfile-size=4096", "keyfile-offset=512", "header=/boot/header"},
	})
	if err := p.Validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}
}

func TestValidateRejectsUnknownOption(t *testing.T) {
	p := impl.NewCrypttabPlan()
	mustAdd(t, p, impl.Entry{Name: "data", Device: "/dev/sda1", Options: []string{"trim"}})
	if err := p.Validate(); !errors.Is(err, impl.ErrUnknownOption) {
		t.Fatalf("unknown option: want ErrUnknownOption, got %v", err)
	}
}

func TestValidateRejectsDuplicateOption(t *testing.T) {
	p := impl.NewCrypttabPlan()
	mustAdd(t, p, impl.Entry{Name: "data", Device: "/dev/sda1", Options: []string{"luks", "luks"}})
	if err := p.Validate(); !errors.Is(err, impl.ErrDuplicateOption) {
		t.Fatalf("duplicate option: want ErrDuplicateOption, got %v", err)
	}
}

func TestValidateRejectsInvalidKeyFileSize(t *testing.T) {
	cases := [][]string{
		{"keyfile-size=0"},
		{"keyfile-size=abc"},
		{"keyfile-offset=-4"},
	}
	for _, opts := range cases {
		p := impl.NewCrypttabPlan()
		mustAdd(t, p, impl.Entry{
			Name:    "data",
			Device:  "/dev/sda1",
			KeyFile: "/etc/keys/data.key",
			Options: opts,
		})
		if err := p.Validate(); !errors.Is(err, impl.ErrInvalidOption) {
			t.Fatalf("options %v: want ErrInvalidOption, got %v", opts, err)
		}
	}
}

func TestResolveKeyFile(t *testing.T) {
	p := impl.NewCrypttabPlan()
	mustAdd(t, p, impl.Entry{
		Name:    "data",
		Device:  "/dev/sda1",
		KeyFile: "/etc/keys/data.key",
		Options: []string{"keyfile-size=4096", "keyfile-offset=512"},
	})
	src, err := p.ResolveKey("data")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	want := impl.KeySource{Kind: "keyfile", Path: "/etc/keys/data.key", Size: 4096, Offset: 512}
	if src != want {
		t.Fatalf("source = %+v, want %+v", src, want)
	}
}

func TestResolveKeyScript(t *testing.T) {
	p := impl.NewCrypttabPlan()
	mustAdd(t, p, impl.Entry{
		Name:      "swap",
		Device:    "/dev/sdb1",
		KeyScript: "/usr/sbin/unlock-swap",
		Options:   []string{"luks"},
	})
	src, err := p.ResolveKey("swap")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if src.Kind != "keyscript" || src.Path != "/usr/sbin/unlock-swap" {
		t.Fatalf("source = %+v", src)
	}
}

func TestResolveKeyPrompt(t *testing.T) {
	p := impl.NewCrypttabPlan()
	mustAdd(t, p, impl.Entry{Name: "home", Device: "/dev/sdc1", Options: []string{"luks"}})
	src, err := p.ResolveKey("home")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if src.Kind != "prompt" {
		t.Fatalf("kind = %q, want prompt", src.Kind)
	}
	if _, err := p.ResolveKey("ghost"); !errors.Is(err, impl.ErrUnknownVolume) {
		t.Fatalf("unknown volume: want ErrUnknownVolume, got %v", err)
	}
}

func TestKeyFileOptionsRequireKeyFile(t *testing.T) {
	p := impl.NewCrypttabPlan()
	mustAdd(t, p, impl.Entry{
		Name:    "data",
		Device:  "/dev/sda1",
		Options: []string{"keyfile-size=4096"},
	})
	if err := p.Validate(); !errors.Is(err, impl.ErrInvalidOption) {
		t.Fatalf("size without keyfile: want ErrInvalidOption, got %v", err)
	}
}

func TestBuildKeepsInsertionOrder(t *testing.T) {
	p := impl.NewCrypttabPlan()
	mustAdd(t, p, impl.Entry{Name: "beta", Device: "/dev/sdb1", KeyFile: "/k/b"})
	mustAdd(t, p, impl.Entry{Name: "alpha", Device: "/dev/sda1", KeyFile: "/k/a"})
	mustAdd(t, p, impl.Entry{Name: "gamma", Device: "/dev/sdc1", KeyFile: "/k/c"})
	order, err := p.Order()
	if err != nil {
		t.Fatalf("order: %v", err)
	}
	want := []string{"beta", "alpha", "gamma"}
	if !reflect.DeepEqual(order, want) {
		t.Fatalf("order = %v, want %v", order, want)
	}
	plan, err := p.Plan()
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(plan.Steps) != 3 {
		t.Fatalf("steps = %d, want 3", len(plan.Steps))
	}
	for i, step := range plan.Steps {
		if step.Name != want[i] {
			t.Fatalf("step %d = %q, want %q", i, step.Name, want[i])
		}
	}
}

func TestPlanStepFields(t *testing.T) {
	p := impl.NewCrypttabPlan()
	mustAdd(t, p, impl.Entry{
		Name:    "data",
		Device:  "/dev/sda1",
		KeyFile: "/etc/keys/data.key",
		Options: []string{"luks", "discard"},
	})
	plan, err := p.Plan()
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(plan.Steps) != 1 {
		t.Fatalf("steps = %d, want 1", len(plan.Steps))
	}
	step := plan.Steps[0]
	if step.Name != "data" || step.Device != "/dev/sda1" {
		t.Fatalf("step = %+v", step)
	}
	if step.Source.Kind != "keyfile" || step.Source.Path != "/etc/keys/data.key" {
		t.Fatalf("source = %+v", step.Source)
	}
	if _, ok := step.Options["luks"]; !ok {
		t.Fatalf("options = %v, want luks flag", step.Options)
	}
	if _, ok := step.Options["discard"]; !ok {
		t.Fatalf("options = %v, want discard flag", step.Options)
	}
	if len(step.DependsOn) != 0 {
		t.Fatalf("dependsOn = %v, want empty", step.DependsOn)
	}
}

func TestExecuteAllSuccess(t *testing.T) {
	p := impl.NewCrypttabPlan()
	mustAdd(t, p, impl.Entry{Name: "alpha", Device: "/dev/sda1", KeyFile: "/k/a"})
	mustAdd(t, p, impl.Entry{Name: "beta", Device: "/dev/sdb1", KeyFile: "/k/b"})
	var called []string
	result, err := p.Execute(func(step impl.PlanStep) error {
		called = append(called, step.Name)
		return nil
	})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if !reflect.DeepEqual(called, []string{"alpha", "beta"}) {
		t.Fatalf("called = %v", called)
	}
	if result.Unlocked != 2 || result.Failed != 0 || result.Skipped != 0 {
		t.Fatalf("result = %+v", result)
	}
	if result.Statuses["alpha"] != "unlocked" || result.Statuses["beta"] != "unlocked" {
		t.Fatalf("statuses = %v", result.Statuses)
	}
	if !reflect.DeepEqual(result.Order, []string{"alpha", "beta"}) {
		t.Fatalf("order = %v", result.Order)
	}
}

func TestSnapshotRestore(t *testing.T) {
	p := impl.NewCrypttabPlan()
	mustAdd(t, p, impl.Entry{Name: "data", Device: "/dev/sda1", KeyFile: "/k/data", Options: []string{"luks", "nofail"}})
	mustAdd(t, p, impl.Entry{Name: "swap", Device: "/dev/sdb1", KeyScript: "/sbin/unlock", Options: []string{"discard"}})
	snap, err := p.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Version != 1 {
		t.Fatalf("version = %d, want 1", snap.Version)
	}
	restored := impl.NewCrypttabPlan()
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if !reflect.DeepEqual(p.Entries(), restored.Entries()) {
		t.Fatalf("entries = %+v, want %+v", restored.Entries(), p.Entries())
	}
	if err := restored.Restore(impl.PlanState{Version: 2}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("version 2: want ErrInvalidInput, got %v", err)
	}
	dup := impl.PlanState{
		Version: 1,
		Entries: []impl.Entry{
			{Name: "x", Device: "/dev/sdx1"},
			{Name: "x", Device: "/dev/sdx2"},
		},
	}
	if err := restored.Restore(dup); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("duplicate entries: want ErrInvalidInput, got %v", err)
	}
	if got := len(restored.Entries()); got != 2 {
		t.Fatalf("restored entries = %d, want 2", got)
	}
}

func TestStatsCounters(t *testing.T) {
	p := impl.NewCrypttabPlan()
	mustAdd(t, p, impl.Entry{Name: "alpha", Device: "/dev/sda1", KeyFile: "/k/a"})
	mustAdd(t, p, impl.Entry{Name: "beta", Device: "/dev/sdb1", KeyFile: "/k/b"})
	if err := p.Add(impl.Entry{Name: "alpha", Device: "/dev/sdc1"}); !errors.Is(err, impl.ErrDuplicateVolume) {
		t.Fatalf("duplicate: want ErrDuplicateVolume, got %v", err)
	}
	if _, err := p.Plan(); err != nil {
		t.Fatalf("plan: %v", err)
	}
	if _, err := p.Execute(func(step impl.PlanStep) error { return nil }); err != nil {
		t.Fatalf("execute: %v", err)
	}
	stats := p.Stats()
	if stats.Added != 2 || stats.Rejected < 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if stats.Builds != 1 || stats.Executions != 1 || stats.Unlocked != 2 {
		t.Fatalf("stats = %+v", stats)
	}
}
