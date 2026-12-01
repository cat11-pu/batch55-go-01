package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-auth-10"
)

func routedTable(t *testing.T) *impl.RealmTable {
	t.Helper()
	tbl := impl.NewRealmTable("idp-default")
	if err := tbl.RegisterRealm("idp-a", "Acme"); err != nil {
		t.Fatalf("register realm: %v", err)
	}
	if err := tbl.AddDomain("example.com", "idp-a"); err != nil {
		t.Fatalf("add domain: %v", err)
	}
	if err := tbl.VerifyDomain("example.com"); err != nil {
		t.Fatalf("verify domain: %v", err)
	}
	return tbl
}

func TestRegisterRealmStoresInfo(t *testing.T) {
	tbl := impl.NewRealmTable("idp-default")
	if err := tbl.RegisterRealm("idp-a", "Acme"); err != nil {
		t.Fatalf("register: %v", err)
	}
	info, ok := tbl.Realm("idp-a")
	if !ok {
		t.Fatal("realm should exist")
	}
	if info.Name != "Acme" || info.EntityID != "idp-a" {
		t.Fatalf("realm = %+v, want idp-a/Acme", info)
	}
	if got := tbl.Stats().Realms; got != 1 {
		t.Fatalf("realms = %d, want 1", got)
	}
}

func TestRegisterRealmRejectsDuplicate(t *testing.T) {
	tbl := impl.NewRealmTable("idp-default")
	if err := tbl.RegisterRealm("idp-a", "Acme"); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := tbl.RegisterRealm("idp-a", "Other"); !errors.Is(err, impl.ErrRealmExists) {
		t.Fatalf("duplicate = %v, want ErrRealmExists", err)
	}
	if got := tbl.Stats().Realms; got != 1 {
		t.Fatalf("realms = %d, want 1", got)
	}
}

func TestRegisterRealmRejectsEmpty(t *testing.T) {
	tbl := impl.NewRealmTable("idp-default")
	if err := tbl.RegisterRealm("", "Acme"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty entity = %v, want ErrInvalidInput", err)
	}
	if err := tbl.RegisterRealm("idp-a", "  "); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty name = %v, want ErrInvalidInput", err)
	}
	if got := tbl.Stats().Realms; got != 0 {
		t.Fatalf("realms = %d, want 0", got)
	}
}

func TestAddDomainRequiresKnownRealm(t *testing.T) {
	tbl := impl.NewRealmTable("idp-default")
	if err := tbl.AddDomain("example.com", "idp-x"); !errors.Is(err, impl.ErrUnknownRealm) {
		t.Fatalf("unknown realm = %v, want ErrUnknownRealm", err)
	}
	if got := tbl.Stats().Domains; got != 0 {
		t.Fatalf("domains = %d, want 0", got)
	}
}

func TestAddDomainNormalizesCase(t *testing.T) {
	tbl := impl.NewRealmTable("idp-default")
	if err := tbl.RegisterRealm("idp-a", "Acme"); err != nil {
		t.Fatalf("register realm: %v", err)
	}
	if err := tbl.AddDomain("Corp.Example.COM", "idp-a"); err != nil {
		t.Fatalf("add domain: %v", err)
	}
	route, ok := tbl.Domain("corp.example.com")
	if !ok {
		t.Fatal("domain should be normalized to lower case")
	}
	if route.EntityID != "idp-a" || route.Domain != "corp.example.com" {
		t.Fatalf("route = %+v, want idp-a/corp.example.com", route)
	}
	if route.Verified {
		t.Fatal("fresh domain must not be verified")
	}
}

func TestAddDomainRejectsDuplicate(t *testing.T) {
	tbl := impl.NewRealmTable("idp-default")
	if err := tbl.RegisterRealm("idp-a", "Acme"); err != nil {
		t.Fatalf("register realm: %v", err)
	}
	if err := tbl.AddDomain("example.com", "idp-a"); err != nil {
		t.Fatalf("add domain: %v", err)
	}
	if err := tbl.AddDomain("Example.com", "idp-a"); !errors.Is(err, impl.ErrDomainExists) {
		t.Fatalf("duplicate domain = %v, want ErrDomainExists", err)
	}
}

func TestVerifyDomainIsIdempotent(t *testing.T) {
	tbl := impl.NewRealmTable("idp-default")
	if err := tbl.RegisterRealm("idp-a", "Acme"); err != nil {
		t.Fatalf("register realm: %v", err)
	}
	if err := tbl.AddDomain("example.com", "idp-a"); err != nil {
		t.Fatalf("add domain: %v", err)
	}
	if err := tbl.VerifyDomain("example.com"); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if err := tbl.VerifyDomain("Example.COM"); err != nil {
		t.Fatalf("second verify: %v", err)
	}
	route, ok := tbl.Domain("example.com")
	if !ok || !route.Verified {
		t.Fatalf("route = %+v/%v, want verified", route, ok)
	}
	if got := tbl.Stats().Verified; got != 1 {
		t.Fatalf("verified = %d, want 1", got)
	}
}

func TestVerifyUnknownDomain(t *testing.T) {
	tbl := impl.NewRealmTable("idp-default")
	if err := tbl.VerifyDomain("missing.example"); !errors.Is(err, impl.ErrDomainNotFound) {
		t.Fatalf("verify unknown = %v, want ErrDomainNotFound", err)
	}
}

func TestRouteExactDomain(t *testing.T) {
	tbl := routedTable(t)
	decision, err := tbl.Route("bob@example.com")
	if err != nil {
		t.Fatalf("route: %v", err)
	}
	if decision.EntityID != "idp-a" || decision.MatchedDomain != "example.com" {
		t.Fatalf("decision = %+v, want idp-a matched example.com", decision)
	}
	if decision.Domain != "example.com" || decision.Email != "bob@example.com" {
		t.Fatalf("decision = %+v, want original email and domain", decision)
	}
	if got := tbl.Stats().Routes; got != 1 {
		t.Fatalf("routes = %d, want 1", got)
	}
}

func TestRouteFallsBackToDefault(t *testing.T) {
	tbl := impl.NewRealmTable("idp-default")
	decision, err := tbl.Route("bob@other.test")
	if err != nil {
		t.Fatalf("route: %v", err)
	}
	if decision.EntityID != "idp-default" {
		t.Fatalf("entity = %q, want idp-default", decision.EntityID)
	}
	if decision.MatchedDomain != "" {
		t.Fatalf("matched domain = %q, want empty", decision.MatchedDomain)
	}
	if decision.Domain != "other.test" {
		t.Fatalf("domain = %q, want other.test", decision.Domain)
	}
}

func TestRouteRejectsInvalidEmail(t *testing.T) {
	tbl := impl.NewRealmTable("idp-default")
	for _, email := range []string{"no-at-sign", "@example.com", "bob@"} {
		if _, err := tbl.Route(email); !errors.Is(err, impl.ErrInvalidEmail) {
			t.Fatalf("route(%q) = %v, want ErrInvalidEmail", email, err)
		}
	}
	if got := tbl.Stats().Routes; got != 0 {
		t.Fatalf("routes = %d, want 0", got)
	}
}

func TestProvisionCreatesAccountAndOwner(t *testing.T) {
	tbl := routedTable(t)
	if err := tbl.AddLocalAccount("dave"); err != nil {
		t.Fatalf("add local account: %v", err)
	}
	res, err := tbl.Provision("bob@example.com", "saml:bob")
	if err != nil {
		t.Fatalf("provision: %v", err)
	}
	if !res.Created || res.Account != "bob" || res.EntityID != "idp-a" || res.Subject != "saml:bob" {
		t.Fatalf("result = %+v, want created bob at idp-a", res)
	}
	account, ok := tbl.Lookup("bob")
	if !ok {
		t.Fatal("account should exist")
	}
	if account.EntityID != "idp-a" || account.Subject != "saml:bob" || account.Local {
		t.Fatalf("account = %+v, want federated bob", account)
	}
	if owner, ok := tbl.Owner("saml:bob"); !ok || owner != "bob" {
		t.Fatalf("owner = %q/%v, want bob/true", owner, ok)
	}
	accounts := tbl.Accounts()
	if len(accounts) != 2 || accounts[0] != "bob" || accounts[1] != "dave" {
		t.Fatalf("accounts = %v, want [bob dave]", accounts)
	}
	stats := tbl.Stats()
	if stats.Provisions != 1 || stats.Accounts != 2 {
		t.Fatalf("stats = %+v, want provisions=1 accounts=2", stats)
	}
}

func TestProvisionRejectsDuplicateSubject(t *testing.T) {
	tbl := routedTable(t)
	if _, err := tbl.Provision("bob@example.com", "saml:shared"); err != nil {
		t.Fatalf("first provision: %v", err)
	}
	if _, err := tbl.Provision("carol@example.com", "saml:shared"); !errors.Is(err, impl.ErrSubjectTaken) {
		t.Fatalf("duplicate subject = %v, want ErrSubjectTaken", err)
	}
	if got := len(tbl.Accounts()); got != 1 {
		t.Fatalf("accounts = %d, want 1", got)
	}
	if _, ok := tbl.Owner("saml:shared"); !ok {
		t.Fatal("subject should still belong to the first account")
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	tbl := routedTable(t)
	if _, err := tbl.Provision("bob@example.com", "saml:bob"); err != nil {
		t.Fatalf("provision: %v", err)
	}
	snap := tbl.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	restored := impl.NewRealmTable("idp-default")
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	decision, err := restored.Route("bob@example.com")
	if err != nil {
		t.Fatalf("route after restore: %v", err)
	}
	if decision.EntityID != "idp-a" {
		t.Fatalf("entity = %q, want idp-a", decision.EntityID)
	}
	account, ok := restored.Lookup("bob")
	if !ok || account.Subject != "saml:bob" {
		t.Fatalf("account after restore = %+v/%v, want saml:bob", account, ok)
	}
	stats := restored.Stats()
	if stats.Realms != 1 || stats.Domains != 1 || stats.Verified != 1 {
		t.Fatalf("stats = %+v, want realms=1 domains=1 verified=1", stats)
	}
}

func TestRestoreRejectsUnknownVersion(t *testing.T) {
	tbl := impl.NewRealmTable("idp-default")
	if err := tbl.Restore(impl.RealmSnapshot{Version: 99}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("restore = %v, want ErrInvalidInput", err)
	}
}
