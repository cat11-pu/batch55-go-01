package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch55-go-sys-18"
)

func TestAddNamespaceRejectsDuplicate(t *testing.T) {
	g := impl.NewIfaceMigrationGuard()
	if err := g.AddNamespace("nsA"); err != nil {
		t.Fatalf("add nsA: %v", err)
	}
	if err := g.AddNamespace("nsA"); !errors.Is(err, impl.ErrDuplicate) {
		t.Fatalf("want ErrDuplicate, got %v", err)
	}
}

func TestAddInterfaceRequiresNamespace(t *testing.T) {
	g := impl.NewIfaceMigrationGuard()
	if err := g.AddInterface("nsA", "eth0"); !errors.Is(err, impl.ErrUnknownNamespace) {
		t.Fatalf("want ErrUnknownNamespace, got %v", err)
	}
}

func TestAddInterfaceRejectsDuplicateName(t *testing.T) {
	g := impl.NewIfaceMigrationGuard()
	for _, ns := range []string{"nsA", "nsB"} {
		if err := g.AddNamespace(ns); err != nil {
			t.Fatalf("add %s: %v", ns, err)
		}
	}
	if err := g.AddInterface("nsA", "eth0"); err != nil {
		t.Fatalf("add eth0: %v", err)
	}
	if err := g.AddInterface("nsB", "eth0"); !errors.Is(err, impl.ErrDuplicate) {
		t.Fatalf("want ErrDuplicate, got %v", err)
	}
}

func TestOwnerReportsNamespace(t *testing.T) {
	g := impl.NewIfaceMigrationGuard()
	if err := g.AddNamespace("nsA"); err != nil {
		t.Fatalf("add nsA: %v", err)
	}
	if err := g.AddInterface("nsA", "eth0"); err != nil {
		t.Fatalf("add eth0: %v", err)
	}
	owner, ok := g.Owner("eth0")
	if !ok || owner != "nsA" {
		t.Fatalf("Owner(eth0) = %q,%v", owner, ok)
	}
	if _, ok := g.Owner("eth9"); ok {
		t.Fatalf("unknown interface reported as owned")
	}
}

func TestMoveInterfaceUnknownInterface(t *testing.T) {
	g := impl.NewIfaceMigrationGuard()
	if err := g.AddNamespace("nsA"); err != nil {
		t.Fatalf("add nsA: %v", err)
	}
	if err := g.MoveInterface("ghost", "nsA"); !errors.Is(err, impl.ErrUnknownInterface) {
		t.Fatalf("want ErrUnknownInterface, got %v", err)
	}
}

func TestMoveInterfaceUnknownNamespace(t *testing.T) {
	g := impl.NewIfaceMigrationGuard()
	if err := g.AddNamespace("nsA"); err != nil {
		t.Fatalf("add nsA: %v", err)
	}
	if err := g.AddInterface("nsA", "eth0"); err != nil {
		t.Fatalf("add eth0: %v", err)
	}
	if err := g.MoveInterface("eth0", "nsB"); !errors.Is(err, impl.ErrUnknownNamespace) {
		t.Fatalf("want ErrUnknownNamespace, got %v", err)
	}
}

func TestAddRouteRejectsBadCIDR(t *testing.T) {
	g := impl.NewIfaceMigrationGuard()
	if err := g.AddNamespace("nsA"); err != nil {
		t.Fatalf("add nsA: %v", err)
	}
	if err := g.AddInterface("nsA", "eth0"); err != nil {
		t.Fatalf("add eth0: %v", err)
	}
	if err := g.AddRoute("nsA", "10.0.0.1", "eth0", 100, 200); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestAddRouteUnknownDevice(t *testing.T) {
	g := impl.NewIfaceMigrationGuard()
	if err := g.AddNamespace("nsA"); err != nil {
		t.Fatalf("add nsA: %v", err)
	}
	if err := g.AddRoute("nsA", "10.0.0.0/24", "eth9", 100, 200); !errors.Is(err, impl.ErrUnknownDevice) {
		t.Fatalf("want ErrUnknownDevice, got %v", err)
	}
}

func TestAddRouteRejectsDuplicate(t *testing.T) {
	g := impl.NewIfaceMigrationGuard()
	if err := g.AddNamespace("nsA"); err != nil {
		t.Fatalf("add nsA: %v", err)
	}
	if err := g.AddInterface("nsA", "eth0"); err != nil {
		t.Fatalf("add eth0: %v", err)
	}
	if err := g.AddRoute("nsA", "10.0.0.0/24", "eth0", 100, 200); err != nil {
		t.Fatalf("first route: %v", err)
	}
	if err := g.AddRoute("nsA", "10.0.0.0/24", "eth0", 100, 200); !errors.Is(err, impl.ErrDuplicate) {
		t.Fatalf("want ErrDuplicate, got %v", err)
	}
}

func TestLookupExactPrefix(t *testing.T) {
	g := impl.NewIfaceMigrationGuard()
	if err := g.AddNamespace("nsA"); err != nil {
		t.Fatalf("add nsA: %v", err)
	}
	if err := g.AddInterface("nsA", "eth0"); err != nil {
		t.Fatalf("add eth0: %v", err)
	}
	if err := g.AddRule("nsA", 100, 200); err != nil {
		t.Fatalf("add rule: %v", err)
	}
	if err := g.AddRoute("nsA", "10.0.0.0/24", "eth0", 100, 200); err != nil {
		t.Fatalf("add route: %v", err)
	}
	rt, err := g.Lookup("nsA", "10.0.0.5")
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if rt.Dst != "10.0.0.0/24" || rt.Dev != "eth0" || rt.Table != 200 || rt.State != impl.StateActive {
		t.Fatalf("unexpected route: %+v", rt)
	}
}

func TestLookupLongestPrefix(t *testing.T) {
	g := impl.NewIfaceMigrationGuard()
	if err := g.AddNamespace("nsA"); err != nil {
		t.Fatalf("add nsA: %v", err)
	}
	if err := g.AddInterface("nsA", "eth0"); err != nil {
		t.Fatalf("add eth0: %v", err)
	}
	if err := g.AddRule("nsA", 100, 200); err != nil {
		t.Fatalf("add rule: %v", err)
	}
	if err := g.AddRoute("nsA", "10.0.0.0/8", "eth0", 100, 200); err != nil {
		t.Fatalf("add /8: %v", err)
	}
	if err := g.AddRoute("nsA", "10.1.0.0/16", "eth0", 200, 200); err != nil {
		t.Fatalf("add /16: %v", err)
	}
	rt, err := g.Lookup("nsA", "10.1.2.3")
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if rt.Dst != "10.1.0.0/16" {
		t.Fatalf("lookup picked %q, want 10.1.0.0/16", rt.Dst)
	}
}

func TestLookupLowestMetric(t *testing.T) {
	g := impl.NewIfaceMigrationGuard()
	if err := g.AddNamespace("nsA"); err != nil {
		t.Fatalf("add nsA: %v", err)
	}
	if err := g.AddInterface("nsA", "eth0"); err != nil {
		t.Fatalf("add eth0: %v", err)
	}
	if err := g.AddRule("nsA", 100, 200); err != nil {
		t.Fatalf("add rule: %v", err)
	}
	if err := g.AddRoute("nsA", "10.0.0.0/24", "eth0", 200, 200); err != nil {
		t.Fatalf("add metric 200: %v", err)
	}
	if err := g.AddRoute("nsA", "10.0.0.0/24", "eth0", 100, 200); err != nil {
		t.Fatalf("add metric 100: %v", err)
	}
	rt, err := g.Lookup("nsA", "10.0.0.9")
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if rt.Metric != 100 {
		t.Fatalf("lookup metric = %d, want 100", rt.Metric)
	}
}

func TestLookupNoMatch(t *testing.T) {
	g := impl.NewIfaceMigrationGuard()
	if err := g.AddNamespace("nsA"); err != nil {
		t.Fatalf("add nsA: %v", err)
	}
	if err := g.AddInterface("nsA", "eth0"); err != nil {
		t.Fatalf("add eth0: %v", err)
	}
	if err := g.AddRule("nsA", 100, 200); err != nil {
		t.Fatalf("add rule: %v", err)
	}
	if err := g.AddRoute("nsA", "10.0.0.0/24", "eth0", 100, 200); err != nil {
		t.Fatalf("add route: %v", err)
	}
	if _, err := g.Lookup("nsA", "192.168.1.1"); !errors.Is(err, impl.ErrNoRoute) {
		t.Fatalf("want ErrNoRoute, got %v", err)
	}
}

func TestRulesSortedByPriority(t *testing.T) {
	g := impl.NewIfaceMigrationGuard()
	if err := g.AddNamespace("nsA"); err != nil {
		t.Fatalf("add nsA: %v", err)
	}
	if err := g.AddRule("nsA", 200, 254); err != nil {
		t.Fatalf("add rule 200: %v", err)
	}
	if err := g.AddRule("nsA", 100, 200); err != nil {
		t.Fatalf("add rule 100: %v", err)
	}
	want := []impl.Rule{{Priority: 100, Table: 200}, {Priority: 200, Table: 254}}
	if got := g.Rules("nsA"); !reflect.DeepEqual(got, want) {
		t.Fatalf("Rules() = %+v, want %+v", got, want)
	}
}

func TestAddRuleRejectsDuplicatePriority(t *testing.T) {
	g := impl.NewIfaceMigrationGuard()
	if err := g.AddNamespace("nsA"); err != nil {
		t.Fatalf("add nsA: %v", err)
	}
	if err := g.AddRule("nsA", 100, 200); err != nil {
		t.Fatalf("add rule: %v", err)
	}
	if err := g.AddRule("nsA", 100, 254); !errors.Is(err, impl.ErrDuplicate) {
		t.Fatalf("want ErrDuplicate, got %v", err)
	}
}
