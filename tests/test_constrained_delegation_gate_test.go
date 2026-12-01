package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-auth-15"
)

const (
	spnGateway = "HTTP/gateway.example.com"
	spnApp     = "HTTP/app.example.com"
	spnDB      = "HTTP/db.example.com"
)

func newDelegationFixture(t *testing.T) *impl.DelegationTargets {
	t.Helper()
	d := impl.NewDelegationTargets(impl.DelegationConfig{MaxAudit: 16})
	if err := d.RegisterService(spnGateway, []string{spnApp, spnApp, spnDB}); err != nil {
		t.Fatalf("register service: %v", err)
	}
	return d
}

func delegationRequest() impl.DelegationRequest {
	return impl.DelegationRequest{
		Service:   spnGateway,
		Target:    spnApp,
		Principal: "alice",
		Ticket: impl.Ticket{
			ID:          "ticket-1",
			Principal:   "alice",
			Forwardable: true,
		},
	}
}

func TestRegisterServiceStoresTargets(t *testing.T) {
	d := newDelegationFixture(t)
	targets, ok := d.Targets(spnGateway)
	if !ok {
		t.Fatal("service missing")
	}
	if len(targets) != 2 {
		t.Fatalf("targets = %v, want 2 deduped entries", targets)
	}
	if targets[0] != spnApp || targets[1] != spnDB {
		t.Fatalf("targets = %v, want [%s %s]", targets, spnApp, spnDB)
	}
	if d.Count() != 1 {
		t.Fatalf("count = %d, want 1", d.Count())
	}
}

func TestRegisterServiceRejectsInvalidSPN(t *testing.T) {
	d := impl.NewDelegationTargets(impl.DelegationConfig{MaxAudit: 16})
	if err := d.RegisterService("HTTPapp", []string{spnApp}); !errors.Is(err, impl.ErrInvalidSPN) {
		t.Fatalf("want ErrInvalidSPN, got %v", err)
	}
}

func TestRegisterServiceRejectsEmptyTargets(t *testing.T) {
	d := impl.NewDelegationTargets(impl.DelegationConfig{MaxAudit: 16})
	if err := d.RegisterService(spnGateway, nil); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestRegisterServiceRejectsDuplicate(t *testing.T) {
	d := newDelegationFixture(t)
	if err := d.RegisterService(spnGateway, []string{spnDB}); !errors.Is(err, impl.ErrServiceExists) {
		t.Fatalf("want ErrServiceExists, got %v", err)
	}
}

func TestServicesSorted(t *testing.T) {
	d := impl.NewDelegationTargets(impl.DelegationConfig{MaxAudit: 16})
	if err := d.RegisterService(spnGateway, []string{spnApp}); err != nil {
		t.Fatalf("register gateway: %v", err)
	}
	if err := d.RegisterService("HTTP/db.example.com", []string{spnApp}); err != nil {
		t.Fatalf("register db: %v", err)
	}
	services := d.Services()
	if len(services) != 2 {
		t.Fatalf("services = %v, want 2", services)
	}
	if services[0] != "HTTP/db.example.com" || services[1] != spnGateway {
		t.Fatalf("services = %v, want byte ascending", services)
	}
}

func TestUnregisterService(t *testing.T) {
	d := newDelegationFixture(t)
	if err := d.UnregisterService(spnGateway); err != nil {
		t.Fatalf("unregister: %v", err)
	}
	if _, ok := d.Targets(spnGateway); ok {
		t.Fatal("service should be gone")
	}
	if _, err := d.Delegate(delegationRequest()); !errors.Is(err, impl.ErrServiceUnknown) {
		t.Fatalf("want ErrServiceUnknown, got %v", err)
	}
}

func TestDelegateIssuesTicket(t *testing.T) {
	d := newDelegationFixture(t)
	res, err := d.Delegate(delegationRequest())
	if err != nil {
		t.Fatalf("delegate: %v", err)
	}
	if res.Depth != 1 {
		t.Fatalf("depth = %d, want 1", res.Depth)
	}
	if res.TicketID == "" || res.Service != spnGateway || res.Target != spnApp || res.Principal != "alice" {
		t.Fatalf("result = %+v", res)
	}
}

func TestDelegateUnknownService(t *testing.T) {
	d := newDelegationFixture(t)
	req := delegationRequest()
	req.Service = "HTTP/unknown.example.com"
	if _, err := d.Delegate(req); !errors.Is(err, impl.ErrServiceUnknown) {
		t.Fatalf("want ErrServiceUnknown, got %v", err)
	}
}

func TestDelegateTargetNotListed(t *testing.T) {
	d := newDelegationFixture(t)
	req := delegationRequest()
	req.Target = "HTTP/other.example.com"
	if _, err := d.Delegate(req); !errors.Is(err, impl.ErrTargetNotAllowed) {
		t.Fatalf("want ErrTargetNotAllowed, got %v", err)
	}
}

func TestDelegateEmptyPrincipal(t *testing.T) {
	d := newDelegationFixture(t)
	req := delegationRequest()
	req.Principal = ""
	if _, err := d.Delegate(req); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestAuditLogRecordsRejections(t *testing.T) {
	d := newDelegationFixture(t)
	req := delegationRequest()
	req.Target = "HTTP/other.example.com"
	if _, err := d.Delegate(req); !errors.Is(err, impl.ErrTargetNotAllowed) {
		t.Fatalf("want ErrTargetNotAllowed, got %v", err)
	}
	entries := d.AuditLog()
	if len(entries) != 1 {
		t.Fatalf("audit entries = %d, want 1", len(entries))
	}
	entry := entries[0]
	if entry.Allowed {
		t.Fatal("rejected delegation must be recorded as not allowed")
	}
	if entry.Reason != "target not allowed" || entry.Depth != 1 {
		t.Fatalf("entry = %+v", entry)
	}
	if entry.Target != "HTTP/other.example.com" || entry.Service != spnGateway {
		t.Fatalf("entry = %+v", entry)
	}
}

func TestAuditLogCapped(t *testing.T) {
	d := impl.NewDelegationTargets(impl.DelegationConfig{MaxAudit: 2})
	if err := d.RegisterService(spnGateway, []string{spnApp, spnDB, "HTTP/cache.example.com"}); err != nil {
		t.Fatalf("register: %v", err)
	}
	for _, target := range []string{spnApp, spnDB, "HTTP/cache.example.com"} {
		req := delegationRequest()
		req.Target = target
		if _, err := d.Delegate(req); err != nil {
			t.Fatalf("delegate %s: %v", target, err)
		}
	}
	entries := d.AuditLog()
	if len(entries) != 2 {
		t.Fatalf("audit entries = %d, want 2", len(entries))
	}
	if entries[0].Target != spnDB || entries[1].Target != "HTTP/cache.example.com" {
		t.Fatalf("entries = %+v, want oldest dropped", entries)
	}
}

func TestStatsCounters(t *testing.T) {
	d := newDelegationFixture(t)
	if _, err := d.Delegate(delegationRequest()); err != nil {
		t.Fatalf("delegate: %v", err)
	}
	req := delegationRequest()
	req.Target = "HTTP/other.example.com"
	if _, err := d.Delegate(req); !errors.Is(err, impl.ErrTargetNotAllowed) {
		t.Fatalf("want ErrTargetNotAllowed, got %v", err)
	}
	stats := d.Stats()
	if stats.Delegations != 1 || stats.Rejections != 1 || stats.Services != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	d := newDelegationFixture(t)
	if _, err := d.Delegate(delegationRequest()); err != nil {
		t.Fatalf("delegate: %v", err)
	}
	snap := d.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	restored := impl.NewDelegationTargets(impl.DelegationConfig{MaxAudit: 16})
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	targets, ok := restored.Targets(spnGateway)
	if !ok || len(targets) != 2 {
		t.Fatalf("targets after restore = %v ok=%v", targets, ok)
	}
	if _, err := restored.Delegate(delegationRequest()); err != nil {
		t.Fatalf("delegate after restore: %v", err)
	}
}

func TestRestoreRejectsUnknownVersion(t *testing.T) {
	d := newDelegationFixture(t)
	if err := d.Restore(impl.DelegationSnapshot{Version: 3}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}
