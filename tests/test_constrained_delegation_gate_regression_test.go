package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch55-go-auth-15"
)

func TestDelegateRejectsTargetCaseMismatch(t *testing.T) {
	d := newDelegationFixture(t)
	req := delegationRequest()
	req.Target = "http/app.example.com"

	if _, err := d.Delegate(req); !errors.Is(err, impl.ErrTargetNotAllowed) {
		t.Fatalf("want ErrTargetNotAllowed, got %v", err)
	}
	entries := d.AuditLog()
	entry := entries[len(entries)-1]
	if entry.Allowed || entry.Reason != impl.ErrTargetNotAllowed.Error() || entry.Depth != 1 {
		t.Fatalf("case-mismatch audit = %+v", entry)
	}
	t.Logf("case-mismatch audit: %+v", entry)
}

func TestDelegateRejectsNonForwardableWithoutTicket(t *testing.T) {
	d := newDelegationFixture(t)
	req := delegationRequest()
	req.Ticket.Forwardable = false

	res, err := d.Delegate(req)
	if !errors.Is(err, impl.ErrTicketNotForwardable) {
		t.Fatalf("want ErrTicketNotForwardable, got %v", err)
	}
	if res.TicketID != "" {
		t.Fatalf("rejected request issued ticket %q", res.TicketID)
	}
	if got := d.Snapshot().Seq; got != 0 {
		t.Fatalf("sequence advanced after rejection: %d", got)
	}
	entries := d.AuditLog()
	entry := entries[len(entries)-1]
	if entry.Allowed || entry.Reason != impl.ErrTicketNotForwardable.Error() || entry.Depth != 1 {
		t.Fatalf("non-forwardable audit = %+v", entry)
	}
	t.Logf("non-forwardable rejection code: %s; audit: %+v", err, entry)
}

func TestDelegateRejectsSecondHopAndAuditsDepthTwo(t *testing.T) {
	d := newDelegationFixture(t)
	req := delegationRequest()
	req.Ticket.Delegated = true
	req.Ticket.Depth = 1

	if _, err := d.Delegate(req); !errors.Is(err, impl.ErrDelegationDepth) {
		t.Fatalf("want ErrDelegationDepth, got %v", err)
	}
	entries := d.AuditLog()
	entry := entries[len(entries)-1]
	if entry.Allowed || entry.Reason != impl.ErrDelegationDepth.Error() || entry.Depth != 2 {
		t.Fatalf("second-hop audit = %+v", entry)
	}
	t.Logf("depth-two audit: %+v", entry)
}

func TestConcurrentDelegationsKeepPerRequestDepth(t *testing.T) {
	d := newDelegationFixture(t)
	const workers = 64

	var wg sync.WaitGroup
	ids := make(chan string, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			req := delegationRequest()
			req.Ticket.ID = fmt.Sprintf("ticket-%d", i)
			res, err := d.Delegate(req)
			if err != nil {
				errs <- err
				return
			}
			if res.Depth != 1 {
				errs <- fmt.Errorf("depth = %d, want 1", res.Depth)
				return
			}
			ids <- res.TicketID
		}(i)
	}
	wg.Wait()
	close(errs)
	close(ids)
	for err := range errs {
		t.Error(err)
	}

	seen := make(map[string]bool, workers)
	for id := range ids {
		if id == "" {
			t.Error("empty ticket ID")
		}
		if seen[id] {
			t.Errorf("duplicate ticket ID %q", id)
		}
		seen[id] = true
	}
	if len(seen) != workers {
		t.Fatalf("issued %d tickets, want %d", len(seen), workers)
	}
	for _, entry := range d.AuditLog() {
		if entry.Depth != 1 {
			t.Fatalf("concurrent audit depth = %+v", entry)
		}
	}
}

func TestRestoreTrimsAuditToConfiguredCapacity(t *testing.T) {
	src := impl.NewDelegationTargets(impl.DelegationConfig{MaxAudit: 8})
	if err := src.RegisterService(spnGateway, []string{spnApp, spnDB, "HTTP/cache.example.com"}); err != nil {
		t.Fatalf("register: %v", err)
	}
	for _, target := range []string{spnApp, spnDB, "HTTP/cache.example.com"} {
		req := delegationRequest()
		req.Target = target
		if _, err := src.Delegate(req); err != nil {
			t.Fatalf("delegate %s: %v", target, err)
		}
	}

	restored := impl.NewDelegationTargets(impl.DelegationConfig{MaxAudit: 2})
	if err := restored.Restore(src.Snapshot()); err != nil {
		t.Fatalf("restore: %v", err)
	}
	entries := restored.AuditLog()
	if len(entries) != 2 || entries[0].Target != spnDB || entries[1].Target != "HTTP/cache.example.com" {
		t.Fatalf("restored audit = %+v", entries)
	}
	if got := restored.Snapshot().Seq; got != 3 {
		t.Fatalf("restored sequence = %d, want 3", got)
	}
}
