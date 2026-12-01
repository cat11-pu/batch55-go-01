package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch55-go-sys-30"
)

func TestValidateOptionFormsAndKeyConflict(t *testing.T) {
	tests := []struct {
		name string
		opts []string
		want error
	}{
		{name: "case insensitive", opts: []string{"LUKS", "NoFail"}},
		{name: "switch value", opts: []string{"luks=1"}, want: impl.ErrInvalidOption},
		{name: "empty header", opts: []string{"header="}, want: impl.ErrInvalidOption},
		{name: "duplicate case", opts: []string{"luks", "LUKS"}, want: impl.ErrDuplicateOption},
		{name: "unknown", opts: []string{"trim"}, want: impl.ErrUnknownOption},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			p := impl.NewCrypttabPlan()
			mustAdd(t, p, impl.Entry{Name: "data", Device: "/dev/sda1", KeyFile: "/k", Options: test.opts})
			if err := p.Validate(); !errors.Is(err, test.want) {
				t.Fatalf("validate = %v, want %v", err, test.want)
			}
		})
	}

	p := impl.NewCrypttabPlan()
	mustAdd(t, p, impl.Entry{Name: "data", Device: "/dev/sda1", KeyFile: "/k", KeyScript: "/s"})
	if err := p.Validate(); !errors.Is(err, impl.ErrKeySourceConflict) {
		t.Fatalf("conflict = %v", err)
	}
	if _, err := p.Plan(); !errors.Is(err, impl.ErrKeySourceConflict) {
		t.Fatalf("plan conflict = %v", err)
	}
}

func TestDependencyOrderAndIgnoredDevices(t *testing.T) {
	p := impl.NewCrypttabPlan()
	mustAdd(t, p, impl.Entry{Name: "top", Device: "/dev/mapper/middle", KeyFile: "/k/top"})
	mustAdd(t, p, impl.Entry{Name: "middle", Device: "/dev/mapper/base", KeyFile: "/k/middle"})
	mustAdd(t, p, impl.Entry{Name: "outside", Device: "/dev/mapper/not-registered", KeyFile: "/k/outside"})
	mustAdd(t, p, impl.Entry{Name: "base", Device: "/dev/sda1", KeyFile: "/k/base"})
	mustAdd(t, p, impl.Entry{Name: "plain", Device: "/dev/sdb1", KeyFile: "/k/plain"})

	order, err := p.Order()
	if err != nil {
		t.Fatalf("order: %v", err)
	}
	want := []string{"outside", "base", "middle", "top", "plain"}
	if !reflect.DeepEqual(order, want) {
		t.Fatalf("order = %v, want %v", order, want)
	}

	plan, err := p.Plan()
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if got := plan.Steps[3].DependsOn; !reflect.DeepEqual(got, []string{"middle"}) {
		t.Fatalf("top dependencies = %v", got)
	}
	if got := plan.Steps[0].DependsOn; len(got) != 0 {
		t.Fatalf("outside dependencies = %v", got)
	}
}

func TestCycleIsAtomicAndCanBeFixed(t *testing.T) {
	p := impl.NewCrypttabPlan()
	mustAdd(t, p, impl.Entry{Name: "a", Device: "/dev/mapper/b"})
	mustAdd(t, p, impl.Entry{Name: "b", Device: "/dev/mapper/a"})

	plan, err := p.Plan()
	if !errors.Is(err, impl.ErrCycle) {
		t.Fatalf("cycle = %v", err)
	}
	if len(plan.Steps) != 0 {
		t.Fatalf("cycle plan = %+v", plan)
	}
	if got := len(p.Entries()); got != 2 {
		t.Fatalf("entries after cycle = %d", got)
	}

	if err := p.Load([]impl.Entry{
		{Name: "a", Device: "/dev/mapper/b"},
		{Name: "b", Device: "/dev/sdb1"},
	}); err != nil {
		t.Fatalf("load fixed: %v", err)
	}
	order, err := p.Order()
	if err != nil {
		t.Fatalf("fixed order: %v", err)
	}
	if !reflect.DeepEqual(order, []string{"b", "a"}) {
		t.Fatalf("fixed order = %v", order)
	}
}

func TestSelfCycleIsRejected(t *testing.T) {
	p := impl.NewCrypttabPlan()
	mustAdd(t, p, impl.Entry{Name: "self", Device: "/dev/mapper/self"})
	if _, err := p.Plan(); !errors.Is(err, impl.ErrCycle) {
		t.Fatalf("self cycle = %v", err)
	}
}

func TestExecuteNofailPropagationAndHardAbort(t *testing.T) {
	nofail := impl.NewCrypttabPlan()
	mustAdd(t, nofail, impl.Entry{Name: "base", Device: "/dev/sda1", Options: []string{"nofail"}})
	mustAdd(t, nofail, impl.Entry{Name: "child", Device: "/dev/mapper/base"})
	mustAdd(t, nofail, impl.Entry{Name: "grandchild", Device: "/dev/mapper/child"})
	mustAdd(t, nofail, impl.Entry{Name: "other", Device: "/dev/sdb1"})

	result, err := nofail.Execute(func(step impl.PlanStep) error {
		if step.Name == "base" {
			return errors.New("bad key")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("nofail execute: %v", err)
	}
	want := map[string]string{
		"base":       "failed",
		"child":      "skipped",
		"grandchild": "skipped",
		"other":      "unlocked",
	}
	if !reflect.DeepEqual(result.Statuses, want) {
		t.Fatalf("statuses = %v, want %v", result.Statuses, want)
	}
	if result.Unlocked != 1 || result.Failed != 1 || result.Skipped != 2 {
		t.Fatalf("counts = %+v", result)
	}

	hard := impl.NewCrypttabPlan()
	mustAdd(t, hard, impl.Entry{Name: "a", Device: "/dev/sda1"})
	mustAdd(t, hard, impl.Entry{Name: "b", Device: "/dev/sdb1"})
	mustAdd(t, hard, impl.Entry{Name: "c", Device: "/dev/sdc1"})
	result, err = hard.Execute(func(step impl.PlanStep) error {
		if step.Name == "b" {
			return errors.New("bad key")
		}
		return nil
	})
	if !errors.Is(err, impl.ErrUnlockFailed) {
		t.Fatalf("hard execute = %v", err)
	}
	want = map[string]string{"a": "unlocked", "b": "failed", "c": "skipped"}
	if !reflect.DeepEqual(result.Statuses, want) {
		t.Fatalf("hard statuses = %v, want %v", result.Statuses, want)
	}
	if result.Unlocked != 1 || result.Failed != 1 || result.Skipped != 1 {
		t.Fatalf("hard counts = %+v", result)
	}
	if !reflect.DeepEqual(result.Order, []string{"a", "b", "c"}) {
		t.Fatalf("hard order = %v", result.Order)
	}
}

func TestRestoreAtomicAndSnapshotIndependent(t *testing.T) {
	p := impl.NewCrypttabPlan()
	mustAdd(t, p, impl.Entry{
		Name:    "data",
		Device:  "/dev/sda1",
		KeyFile: "/k/data",
		Options: []string{"LUKS", "keyfile-size=4096", "keyfile-offset=8"},
	})
	snap, err := p.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	snap.Entries[0].Options[0] = "changed"
	snap.Entries[0].Name = "changed"
	if p.Entries()[0].Name != "data" || p.Entries()[0].Options[0] != "LUKS" {
		t.Fatalf("snapshot aliases table: %+v", p.Entries())
	}

	restored := impl.NewCrypttabPlan()
	if err := restored.Restore(impl.PlanState{Version: 1, Entries: []impl.Entry{p.Entries()[0]}}); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if !reflect.DeepEqual(restored.Entries(), p.Entries()) {
		t.Fatalf("restored = %+v", restored.Entries())
	}

	before := restored.Entries()
	invalid := impl.PlanState{Version: 1, Entries: []impl.Entry{{Name: "x", Device: "/dev/sdx1"}, {Name: "x", Device: "/dev/sdx2"}}}
	if err := restored.Restore(invalid); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("invalid restore = %v", err)
	}
	if !reflect.DeepEqual(restored.Entries(), before) {
		t.Fatalf("restore overwrote table: %+v", restored.Entries())
	}
}

func TestConcurrentReadsAndBuilds(t *testing.T) {
	p := impl.NewCrypttabPlan()
	for i := 0; i < 100; i++ {
		name := string(rune('a' + i%26))
		name += string(rune('a' + i/26))
		mustAdd(t, p, impl.Entry{Name: name, Device: "/dev/sda" + string(rune('0'+i%10)), KeyFile: "/k/" + name})
	}

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				if _, err := p.Plan(); err != nil {
					t.Errorf("plan: %v", err)
					return
				}
				_ = p.Entries()
				_ = p.Stats()
			}
		}()
	}
	wg.Wait()
}
