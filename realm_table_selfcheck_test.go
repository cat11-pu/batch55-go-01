package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
)

func selfCheckMustRegister(t *testing.T, tbl *RealmTable, entityID, name string) {
	t.Helper()
	if err := tbl.RegisterRealm(entityID, name); err != nil {
		t.Fatalf("RegisterRealm(%q): %v", entityID, err)
	}
}

func selfCheckMustAddVerifiedDomain(t *testing.T, tbl *RealmTable, domain, entityID string) {
	t.Helper()
	if err := tbl.AddDomain(domain, entityID); err != nil {
		t.Fatalf("AddDomain(%q): %v", domain, err)
	}
	if err := tbl.VerifyDomain(domain); err != nil {
		t.Fatalf("VerifyDomain(%q): %v", domain, err)
	}
}

// TestSelfCheckLongestSuffixWins covers behavior 5: overlapping verified
// suffixes resolve to the longest route domain.
func TestSelfCheckLongestSuffixWins(t *testing.T) {
	tbl := NewRealmTable("idp-default")
	selfCheckMustRegister(t, tbl, "idp-root", "Root")
	selfCheckMustRegister(t, tbl, "idp-branch", "Branch")
	selfCheckMustAddVerifiedDomain(t, tbl, "example.com", "idp-root")
	selfCheckMustAddVerifiedDomain(t, tbl, "b.example.com", "idp-branch")

	decision, err := tbl.Route("lin@a.b.example.com")
	if err != nil {
		t.Fatalf("Route: %v", err)
	}
	if decision.MatchedDomain != "b.example.com" || decision.EntityID != "idp-branch" {
		t.Fatalf("decision = %+v, want b.example.com/idp-branch", decision)
	}

	for i := 0; i < 50; i++ {
		again, err := tbl.Route("lin@a.b.example.com")
		if err != nil || again != decision {
			t.Fatalf("repeat route %d: %+v err=%v (first %+v)", i, again, err, decision)
		}
	}
}

// TestSelfCheckUnverifiedLongerSuffixSkipped covers behavior 6.
func TestSelfCheckUnverifiedLongerSuffixSkipped(t *testing.T) {
	tbl := NewRealmTable("idp-default")
	selfCheckMustRegister(t, tbl, "idp-root", "Root")
	selfCheckMustRegister(t, tbl, "idp-legacy", "Legacy")
	selfCheckMustAddVerifiedDomain(t, tbl, "example.com", "idp-root")
	if err := tbl.AddDomain("b.example.com", "idp-legacy"); err != nil {
		t.Fatalf("AddDomain unverified: %v", err)
	}

	decision, err := tbl.Route("u@a.b.example.com")
	if err != nil {
		t.Fatalf("Route: %v", err)
	}
	if decision.MatchedDomain != "example.com" || decision.EntityID != "idp-root" {
		t.Fatalf("decision = %+v, want example.com/idp-root because longer suffix is unverified", decision)
	}

	// An even longer unverified suffix must never win.
	if err := tbl.AddDomain("zzz.example.com", "idp-legacy"); err != nil {
		t.Fatalf("AddDomain zzz: %v", err)
	}
	decision, err = tbl.Route("u@a.zzz.example.com")
	if err != nil {
		t.Fatalf("Route zzz: %v", err)
	}
	if decision.MatchedDomain != "example.com" {
		t.Fatalf("decision = %+v, want example.com", decision)
	}

	// Once the longer suffix is verified it takes over.
	if err := tbl.VerifyDomain("ZZZ.Example.COM"); err != nil {
		t.Fatalf("VerifyDomain normalized: %v", err)
	}
	decision, err = tbl.Route("u@a.zzz.example.com")
	if err != nil {
		t.Fatalf("Route after verify: %v", err)
	}
	if decision.MatchedDomain != "zzz.example.com" || decision.EntityID != "idp-legacy" {
		t.Fatalf("decision = %+v, want zzz.example.com/idp-legacy", decision)
	}
}

// TestSelfCheckNormalizationAndInvalidEmails exercises rule 1 end to end.
func TestSelfCheckNormalizationAndInvalidEmails(t *testing.T) {
	tbl := NewRealmTable("idp-default")
	selfCheckMustRegister(t, tbl, "idp-a", "Acme")
	if err := tbl.AddDomain("  Corp.Example.COM  ", "idp-a"); err != nil {
		t.Fatalf("AddDomain padded: %v", err)
	}
	if route, ok := tbl.Domain("corp.example.com"); !ok || route.Domain != "corp.example.com" {
		t.Fatalf("Domain normalized = %+v/%v", route, ok)
	}
	if err := tbl.VerifyDomain(" CORP.EXAMPLE.COM "); err != nil {
		t.Fatalf("VerifyDomain padded: %v", err)
	}

	valid := []string{
		"Bob@Corp.Example.COM",
		"  Bob@corp.example.com  ",
		"a.b@mail.corp.example.com",
	}
	for _, email := range valid {
		decision, err := tbl.Route(email)
		if err != nil {
			t.Fatalf("Route(%q): %v", email, err)
		}
		if decision.EntityID != "idp-a" || decision.MatchedDomain != "corp.example.com" {
			t.Fatalf("Route(%q) = %+v", email, decision)
		}
	}

	invalid := []string{"", "no-at-sign", "@example.com", "bob@", "bob@example", "a@b"}
	for _, email := range invalid {
		if _, err := tbl.Route(email); !errors.Is(err, ErrInvalidEmail) {
			t.Fatalf("Route(%q) err = %v, want ErrInvalidEmail", email, err)
		}
	}
	if got := tbl.Stats().Routes; got != len(valid) {
		t.Fatalf("Routes = %d, want %d (failed routes must not count)", got, len(valid))
	}
}

// TestSelfCheckConflictLeavesNoTrace verifies rule 10 and the atomicity
// hard constraint: a name collision with a local account leaves neither the
// account table nor the subject-ownership table touched.
func TestSelfCheckConflictLeavesNoTrace(t *testing.T) {
	tbl := NewRealmTable("idp-default")
	selfCheckMustRegister(t, tbl, "idp-a", "Acme")
	selfCheckMustAddVerifiedDomain(t, tbl, "example.com", "idp-a")
	if err := tbl.AddLocalAccount("Collide"); err != nil {
		t.Fatalf("AddLocalAccount: %v", err)
	}

	_, err := tbl.Provision("Collide@Example.com", "saml:collide-1")
	if !errors.Is(err, ErrAccountConflict) {
		t.Fatalf("Provision conflict = %v, want ErrAccountConflict", err)
	}

	accounts := tbl.Accounts()
	if len(accounts) != 1 || accounts[0] != "collide" {
		t.Fatalf("accounts after conflict = %v, want [collide]", accounts)
	}
	account, ok := tbl.Lookup("COLLIDE")
	if !ok {
		t.Fatal("local account must still be queryable case-insensitively")
	}
	if !account.Local || account.Subject != "" || account.EntityID != "" {
		t.Fatalf("local account was mutated: %+v", account)
	}
	if owner, ok := tbl.Owner("saml:collide-1"); ok {
		t.Fatalf("subject ownership leaked after conflict: owner=%q", owner)
	}
	stats := tbl.Stats()
	if stats.Accounts != 1 || stats.Conflicts != 1 || stats.Provisions != 0 {
		t.Fatalf("stats after conflict = %+v", stats)
	}
}

// TestSelfCheckSubjectTakenKeepsOwnership verifies rule 9.
func TestSelfCheckSubjectTakenKeepsOwnership(t *testing.T) {
	tbl := NewRealmTable("idp-default")
	selfCheckMustRegister(t, tbl, "idp-a", "Acme")
	selfCheckMustAddVerifiedDomain(t, tbl, "example.com", "idp-a")

	first, err := tbl.Provision("bob@example.com", "saml:shared")
	if err != nil || !first.Created {
		t.Fatalf("first provision = %+v, %v", first, err)
	}
	_, err = tbl.Provision("carol@example.com", "saml:shared")
	if !errors.Is(err, ErrSubjectTaken) {
		t.Fatalf("second provision = %v, want ErrSubjectTaken", err)
	}
	if owner, ok := tbl.Owner("saml:shared"); !ok || owner != "bob" {
		t.Fatalf("owner = %q/%v, want bob/true", owner, ok)
	}
	if names := tbl.Accounts(); len(names) != 1 || names[0] != "bob" {
		t.Fatalf("accounts = %v, want [bob]", names)
	}
	if stats := tbl.Stats(); stats.Provisions != 1 {
		t.Fatalf("Provisions = %d, want 1", stats.Provisions)
	}
}

// TestSelfCheckIdempotentReprovision returns the existing binding.
func TestSelfCheckIdempotentReprovision(t *testing.T) {
	tbl := NewRealmTable("idp-default")
	selfCheckMustRegister(t, tbl, "idp-a", "Acme")
	selfCheckMustAddVerifiedDomain(t, tbl, "example.com", "idp-a")

	first, err := tbl.Provision("bob@example.com", "saml:bob")
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	second, err := tbl.Provision("bob@example.com", "saml:bob")
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	if second.Created || second.Account != first.Account || second.EntityID != first.EntityID {
		t.Fatalf("retry result = %+v, want existing account with Created=false", second)
	}
	if stats := tbl.Stats(); stats.Provisions != 1 || stats.Accounts != 1 {
		t.Fatalf("stats = %+v, want single provision/account", stats)
	}
}

// TestSelfCheckNoRouteWhenDefaultEmpty covers behavior 8's ErrNoRoute.
func TestSelfCheckNoRouteWhenDefaultEmpty(t *testing.T) {
	tbl := NewRealmTable("")
	_, err := tbl.Provision("someone@unknown.test", "subj")
	if !errors.Is(err, ErrNoRoute) {
		t.Fatalf("Provision = %v, want ErrNoRoute", err)
	}
	if _, err := tbl.Provision("bad-email", "subj"); !errors.Is(err, ErrInvalidEmail) {
		t.Fatalf("Provision invalid email = %v, want ErrInvalidEmail", err)
	}
}

// TestSelfCheckConcurrentDistinctSubjects hammers one account name with
// distinct subjects: exactly one create wins, all losers are conflicts and
// no subject/account trace is left by failed attempts.
func TestSelfCheckConcurrentDistinctSubjects(t *testing.T) {
	tbl := NewRealmTable("idp-default")
	selfCheckMustRegister(t, tbl, "idp-a", "Acme")
	selfCheckMustAddVerifiedDomain(t, tbl, "example.com", "idp-a")

	const workers = 64
	var wg sync.WaitGroup
	var success, conflict, otherErr int64
	var mu sync.Mutex

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := tbl.Provision(fmt.Sprintf("race@example.com"), fmt.Sprintf("saml:race-%d", i))
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				success++
			case errors.Is(err, ErrAccountConflict):
				conflict++
			default:
				otherErr++
				t.Errorf("unexpected provision error: %v", err)
			}
		}(i)
	}
	wg.Wait()

	if success != 1 {
		t.Fatalf("successes = %d, want exactly 1", success)
	}
	if conflict != workers-1 {
		t.Fatalf("conflicts = %d, want %d", conflict, workers-1)
	}
	stats := tbl.Stats()
	if stats.Accounts != 1 || stats.Provisions != 1 || stats.Conflicts != workers-1 {
		t.Fatalf("stats = %+v", stats)
	}
	names := tbl.Accounts()
	if len(names) != 1 || names[0] != "race" {
		t.Fatalf("accounts = %v, want [race]", names)
	}
	bound := 0
	for i := 0; i < workers; i++ {
		if owner, ok := tbl.Owner(fmt.Sprintf("saml:race-%d", i)); ok {
			bound++
			if owner != "race" {
				t.Fatalf("subject %d owned by %q", i, owner)
			}
		}
	}
	if bound != 1 {
		t.Fatalf("bound subjects = %d, want exactly 1", bound)
	}
}

// TestSelfCheckConcurrentSameSubject simulates duplicate login requests with
// the same external subject; the binding must converge to one account.
func TestSelfCheckConcurrentSameSubject(t *testing.T) {
	tbl := NewRealmTable("idp-default")
	selfCheckMustRegister(t, tbl, "idp-a", "Acme")
	selfCheckMustAddVerifiedDomain(t, tbl, "example.com", "idp-a")

	const workers = 64
	var wg sync.WaitGroup
	var created, existing, failed int64
	var mu sync.Mutex

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := tbl.Provision("same@example.com", "saml:same")
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err != nil:
				failed++
				t.Errorf("same-subject provision failed: %v", err)
			case res.Created:
				created++
			default:
				existing++
			}
		}()
	}
	wg.Wait()

	if created != 1 || existing != workers-1 || failed != 0 {
		t.Fatalf("created=%d existing=%d failed=%d", created, existing, failed)
	}
	if owner, ok := tbl.Owner("saml:same"); !ok || owner != "same" {
		t.Fatalf("owner = %q/%v", owner, ok)
	}
	if stats := tbl.Stats(); stats.Accounts != 1 || stats.Provisions != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

// TestSelfCheckConcurrentLocalConflict hammers a pre-seeded local account.
func TestSelfCheckConcurrentLocalConflict(t *testing.T) {
	tbl := NewRealmTable("idp-default")
	selfCheckMustRegister(t, tbl, "idp-a", "Acme")
	selfCheckMustAddVerifiedDomain(t, tbl, "example.com", "idp-a")
	if err := tbl.AddLocalAccount("locked"); err != nil {
		t.Fatal(err)
	}

	const workers = 32
	var wg sync.WaitGroup
	conflicts := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := tbl.Provision("locked@example.com", fmt.Sprintf("saml:locked-%d", i))
			conflicts <- err
		}(i)
	}
	wg.Wait()
	close(conflicts)

	count := 0
	for err := range conflicts {
		if !errors.Is(err, ErrAccountConflict) {
			t.Fatalf("err = %v, want ErrAccountConflict", err)
		}
		count++
	}
	if count != workers {
		t.Fatalf("conflict results = %d, want %d", count, workers)
	}
	if names := tbl.Accounts(); len(names) != 1 || names[0] != "locked" {
		t.Fatalf("accounts = %v", names)
	}
	for i := 0; i < workers; i++ {
		if _, ok := tbl.Owner(fmt.Sprintf("saml:locked-%d", i)); ok {
			t.Fatalf("failed conflict left owner trace for subject %d", i)
		}
	}
	if stats := tbl.Stats(); stats.Conflicts != workers || stats.Accounts != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

// TestSelfCheckSnapshotOrderingAndRestoreRecovery verifies sorted output and
// that a restored table behaves identically for routing, verification and
// ownership, including across a simulated restart into a fresh instance.
func TestSelfCheckSnapshotOrderingAndRestoreRecovery(t *testing.T) {
	tbl := NewRealmTable("idp-default")
	selfCheckMustRegister(t, tbl, "idp-zeta", "Zeta")
	selfCheckMustRegister(t, tbl, "idp-alpha", "Alpha")
	selfCheckMustAddVerifiedDomain(t, tbl, "zeta.example", "idp-zeta")
	selfCheckMustAddVerifiedDomain(t, tbl, "alpha.example", "idp-alpha")
	if err := tbl.AddDomain("pending.example", "idp-alpha"); err != nil {
		t.Fatal(err)
	}
	if err := tbl.AddLocalAccount("zoe"); err != nil {
		t.Fatal(err)
	}
	if _, err := tbl.Provision("alpha.user@alpha.example", "saml:alpha-user"); err != nil {
		t.Fatal(err)
	}
	if _, err := tbl.Provision("zeta.user@zeta.example", "saml:zeta-user"); err != nil {
		t.Fatal(err)
	}
	if err := tbl.AddLocalAccount("collide"); err != nil {
		t.Fatal(err)
	}
	if _, err := tbl.Provision("collide@alpha.example", "saml:collide-new"); !errors.Is(err, ErrAccountConflict) {
		t.Fatal("expected conflict for collide")
	}

	snap := tbl.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("version = %d", snap.Version)
	}
	wantRealms := []string{"idp-alpha", "idp-zeta"}
	for i, want := range wantRealms {
		if snap.Realms[i].EntityID != want {
			t.Fatalf("Realms[%d] = %q, want %q (full: %+v)", i, snap.Realms[i].EntityID, want, snap.Realms)
		}
	}
	wantDomains := []string{"alpha.example", "pending.example", "zeta.example"}
	for i, want := range wantDomains {
		if snap.Domains[i].Domain != want {
			t.Fatalf("Domains[%d] = %q, want %q (full: %+v)", i, snap.Domains[i].Domain, want, snap.Domains)
		}
	}
	wantAccounts := []string{"alpha.user", "collide", "zeta.user", "zoe"}
	for i, want := range wantAccounts {
		if snap.Accounts[i].Name != want {
			t.Fatalf("Accounts[%d] = %q, want %q (full: %+v)", i, snap.Accounts[i].Name, want, snap.Accounts)
		}
	}
	if !snap.Domains[0].Verified || snap.Domains[1].Verified || !snap.Domains[2].Verified {
		t.Fatalf("verification flags not preserved in snapshot: %+v", snap.Domains)
	}

	// Snapshot must be a detached copy: mutating the live table afterwards
	// must not change the already-taken snapshot.
	if err := tbl.RegisterRealm("idp-later", "Later"); err != nil {
		t.Fatal(err)
	}
	if len(snap.Realms) != 2 {
		t.Fatalf("snapshot mutated after live change: %d realms", len(snap.Realms))
	}

	restored := NewRealmTable("idp-other-default")
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}

	emails := []string{
		"alpha.user@alpha.example",
		"zeta.user@zeta.example",
		"someone@pending.example", // pending domain unverified -> fallback
		"a.b@alpha.example",
		"stranger@unknown.test",
	}
	for _, email := range emails {
		before, err := tbl.Route(email)
		if err != nil {
			t.Fatalf("live Route(%q): %v", email, err)
		}
		after, err := restored.Route(email)
		if err != nil {
			t.Fatalf("restored Route(%q): %v", email, err)
		}
		// Compare routing-relevant fields; route counters differ by call count.
		if before.Domain != after.Domain || before.MatchedDomain != after.MatchedDomain || before.EntityID != after.EntityID {
			t.Fatalf("route mismatch for %q: live=%+v restored=%+v", email, before, after)
		}
	}

	if owner, ok := restored.Owner("saml:alpha-user"); !ok || owner != "alpha.user" {
		t.Fatalf("restored owner alpha = %q/%v", owner, ok)
	}
	if owner, ok := restored.Owner("saml:zeta-user"); !ok || owner != "zeta.user" {
		t.Fatalf("restored owner zeta = %q/%v", owner, ok)
	}
	if _, ok := restored.Owner("saml:collide-new"); ok {
		t.Fatal("failed conflict subject must not be restored as ownership")
	}
	account, ok := restored.Lookup("collide")
	if !ok || !account.Local {
		t.Fatalf("restored local collide = %+v/%v", account, ok)
	}
	if got := restored.Accounts(); len(got) != len(wantAccounts) {
		t.Fatalf("restored accounts = %v", got)
	}
	restoredStats := restored.Stats()
	if restoredStats.Realms != 2 || restoredStats.Domains != 3 || restoredStats.Verified != 2 ||
		restoredStats.Accounts != 4 || restoredStats.Provisions != 2 || restoredStats.Conflicts != 1 {
		t.Fatalf("restored stats = %+v", restoredStats)
	}

	// Unknown snapshot versions are rejected without touching state.
	before := restored.Stats()
	if err := restored.Restore(RealmSnapshot{Version: 2}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("Restore v2 = %v, want ErrInvalidInput", err)
	}
	if after := restored.Stats(); after != before {
		t.Fatalf("state changed after rejected restore: before=%+v after=%+v", before, after)
	}
}

// TestSelfCheckAddLocalAccountValidation checks blank names are rejected.
func TestSelfCheckAddLocalAccountValidation(t *testing.T) {
	tbl := NewRealmTable("idp-default")
	if err := tbl.AddLocalAccount("   "); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("blank local account = %v, want ErrInvalidInput", err)
	}
	if got := tbl.Stats().Accounts; got != 0 {
		t.Fatalf("accounts = %d, want 0", got)
	}
}
