package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-auth-06"
)

type fakeClock struct {
	t time.Time
}

func (c *fakeClock) now() time.Time {
	return c.t
}

func (c *fakeClock) advance(d time.Duration) {
	c.t = c.t.Add(d)
}

func newGraph(ttl time.Duration, limit int) *impl.LinkGraph {
	return impl.NewLinkGraph(impl.LinkConfig{QuarantineTTL: ttl, QuarantineCapacity: limit})
}

func newGraphAt(ttl time.Duration, limit int, clock *fakeClock) *impl.LinkGraph {
	return impl.NewLinkGraph(impl.LinkConfig{QuarantineTTL: ttl, QuarantineCapacity: limit, Now: clock.now})
}

func TestLinkStoresOwner(t *testing.T) {
	g := newGraph(0, 0)
	if err := g.Link("acct-a", "GitHub", "42"); err != nil {
		t.Fatalf("link: %v", err)
	}
	owner, ok := g.Owner("github", "42")
	if !ok || owner != "acct-a" {
		t.Fatalf("owner = %q/%v, want acct-a/true", owner, ok)
	}
	links := g.ListLinks("acct-a")
	if len(links) != 1 {
		t.Fatalf("links = %d, want 1", len(links))
	}
	want := impl.Link{AccountID: "acct-a", Provider: "github", Subject: "42"}
	if links[0] != want {
		t.Fatalf("link = %+v, want %+v", links[0], want)
	}
}

func TestLinkRejectsEmptyIdentifier(t *testing.T) {
	g := newGraph(0, 0)
	cases := [][3]string{
		{"", "github", "42"},
		{"acct-a", "", "42"},
		{"acct-a", "github", ""},
	}
	for _, c := range cases {
		if err := g.Link(c[0], c[1], c[2]); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("link(%q,%q,%q) = %v, want ErrInvalidInput", c[0], c[1], c[2], err)
		}
	}
	if got := g.Count(); got != 0 {
		t.Fatalf("count = %d, want 0", got)
	}
}

func TestLinkRejectsDuplicateOnSameAccount(t *testing.T) {
	g := newGraph(0, 0)
	if err := g.Link("acct-a", "github", "42"); err != nil {
		t.Fatalf("link: %v", err)
	}
	if err := g.Link("acct-a", "github", "42"); !errors.Is(err, impl.ErrAlreadyLinked) {
		t.Fatalf("second link = %v, want ErrAlreadyLinked", err)
	}
	if got := g.Count(); got != 1 {
		t.Fatalf("count = %d, want 1", got)
	}
}

func TestLinkRejectsSubjectOwnedByAnother(t *testing.T) {
	g := newGraph(0, 0)
	if err := g.Link("acct-a", "github", "42"); err != nil {
		t.Fatalf("link a: %v", err)
	}
	if err := g.Link("acct-b", "github", "42"); !errors.Is(err, impl.ErrSubjectTaken) {
		t.Fatalf("link b = %v, want ErrSubjectTaken", err)
	}
	if owner, ok := g.Owner("github", "42"); !ok || owner != "acct-a" {
		t.Fatalf("owner = %q/%v, want acct-a/true", owner, ok)
	}
	if got := g.Count(); got != 1 {
		t.Fatalf("count = %d, want 1", got)
	}
	if got := g.Stats().Rejected; got != 1 {
		t.Fatalf("rejected = %d, want 1", got)
	}
}

func TestLinkNormalizesProvider(t *testing.T) {
	g := newGraph(0, 0)
	if err := g.Link("acct-a", " GitHub ", "42"); err != nil {
		t.Fatalf("link: %v", err)
	}
	for _, provider := range []string{"github", "GitHub", " GITHUB "} {
		owner, ok := g.Owner(provider, "42")
		if !ok || owner != "acct-a" {
			t.Fatalf("owner(%q) = %q/%v, want acct-a/true", provider, owner, ok)
		}
	}
}

func TestLinkListsMultipleLinksSorted(t *testing.T) {
	g := newGraph(0, 0)
	if err := g.Link("acct-a", "google", "bob"); err != nil {
		t.Fatalf("link google: %v", err)
	}
	if err := g.Link("acct-a", "github", "42"); err != nil {
		t.Fatalf("link github: %v", err)
	}
	links := g.ListLinks("acct-a")
	if len(links) != 2 {
		t.Fatalf("links = %d, want 2", len(links))
	}
	if links[0].Provider != "github" || links[1].Provider != "google" {
		t.Fatalf("order = %q,%q, want github,google", links[0].Provider, links[1].Provider)
	}
	if got := g.Count(); got != 2 {
		t.Fatalf("count = %d, want 2", got)
	}
}

func TestUnlinkRemovesOwnership(t *testing.T) {
	g := newGraph(0, 0)
	if err := g.SetPassword("acct-a", true); err != nil {
		t.Fatalf("set password: %v", err)
	}
	if err := g.Link("acct-a", "github", "42"); err != nil {
		t.Fatalf("link: %v", err)
	}
	if err := g.Unlink("acct-a", "github", "42"); err != nil {
		t.Fatalf("unlink: %v", err)
	}
	if _, ok := g.Owner("github", "42"); ok {
		t.Fatal("owner should be gone after unlink")
	}
	if got := len(g.ListLinks("acct-a")); got != 0 {
		t.Fatalf("links = %d, want 0", got)
	}
	if got := g.Count(); got != 0 {
		t.Fatalf("count = %d, want 0", got)
	}
}

func TestUnlinkUnknownReturnsNotLinked(t *testing.T) {
	g := newGraph(0, 0)
	if err := g.Unlink("acct-a", "github", "42"); !errors.Is(err, impl.ErrNotLinked) {
		t.Fatalf("unlink = %v, want ErrNotLinked", err)
	}
}

func TestUnlinkAllLinksOfPasswordAccount(t *testing.T) {
	g := newGraph(0, 0)
	if err := g.SetPassword("acct-a", true); err != nil {
		t.Fatalf("set password: %v", err)
	}
	if err := g.Link("acct-a", "github", "42"); err != nil {
		t.Fatalf("link github: %v", err)
	}
	if err := g.Link("acct-a", "google", "bob"); err != nil {
		t.Fatalf("link google: %v", err)
	}
	if err := g.Unlink("acct-a", "github", "42"); err != nil {
		t.Fatalf("unlink github: %v", err)
	}
	if err := g.Unlink("acct-a", "google", "bob"); err != nil {
		t.Fatalf("unlink google: %v", err)
	}
	if got := g.Count(); got != 0 {
		t.Fatalf("count = %d, want 0", got)
	}
	if !g.HasPassword("acct-a") {
		t.Fatal("password flag should survive unlinks")
	}
}

func TestSetPasswordToggles(t *testing.T) {
	g := newGraph(0, 0)
	if g.HasPassword("acct-a") {
		t.Fatal("fresh account must not report a password")
	}
	if err := g.SetPassword("acct-a", true); err != nil {
		t.Fatalf("enable password: %v", err)
	}
	if !g.HasPassword("acct-a") {
		t.Fatal("password should be enabled")
	}
	if err := g.SetPassword("acct-a", false); err != nil {
		t.Fatalf("disable password: %v", err)
	}
	if g.HasPassword("acct-a") {
		t.Fatal("password should be disabled")
	}
	if err := g.SetPassword("", true); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty account = %v, want ErrInvalidInput", err)
	}
}

func TestSetPasswordCountsAccountInStats(t *testing.T) {
	g := newGraph(0, 0)
	if err := g.SetPassword("solo", true); err != nil {
		t.Fatalf("set password: %v", err)
	}
	stats := g.Stats()
	if stats.Accounts != 1 || stats.Links != 0 {
		t.Fatalf("stats = %+v, want 1 account and 0 links", stats)
	}
}

func TestQuarantineCapacityDropsOldest(t *testing.T) {
	clock := &fakeClock{t: time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)}
	g := newGraphAt(time.Hour, 2, clock)
	if err := g.SetPassword("acct-a", true); err != nil {
		t.Fatalf("set password: %v", err)
	}
	for _, subject := range []string{"1", "2", "3"} {
		if err := g.Link("acct-a", "github", subject); err != nil {
			t.Fatalf("link %s: %v", subject, err)
		}
	}
	for _, subject := range []string{"1", "2", "3"} {
		if err := g.Unlink("acct-a", "github", subject); err != nil {
			t.Fatalf("unlink %s: %v", subject, err)
		}
		clock.advance(time.Minute)
	}
	entries := g.QuarantineList()
	if len(entries) != 2 {
		t.Fatalf("quarantine = %d entries, want 2", len(entries))
	}
	if entries[0].Subject != "2" || entries[1].Subject != "3" {
		t.Fatalf("subjects = %q,%q, want 2,3", entries[0].Subject, entries[1].Subject)
	}
}

func TestStatsAfterLinksAndRejections(t *testing.T) {
	g := newGraph(0, 0)
	if err := g.Link("acct-a", "github", "1"); err != nil {
		t.Fatalf("link a/github: %v", err)
	}
	if err := g.Link("acct-a", "google", "2"); err != nil {
		t.Fatalf("link a/google: %v", err)
	}
	if err := g.Link("acct-b", "github", "9"); err != nil {
		t.Fatalf("link b/github: %v", err)
	}
	if err := g.Link("acct-a", "github", "9"); !errors.Is(err, impl.ErrSubjectTaken) {
		t.Fatalf("conflicting link = %v, want ErrSubjectTaken", err)
	}
	stats := g.Stats()
	if stats.Accounts != 2 || stats.Links != 3 || stats.Rejected != 1 || stats.Quarantined != 0 {
		t.Fatalf("stats = %+v, want accounts=2 links=3 rejected=1 quarantined=0", stats)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	clock := &fakeClock{t: time.Date(2026, 11, 2, 10, 30, 0, 0, time.UTC)}
	g := newGraphAt(time.Hour, 8, clock)
	if err := g.SetPassword("acct-a", true); err != nil {
		t.Fatalf("set password: %v", err)
	}
	if err := g.Link("acct-a", "github", "42"); err != nil {
		t.Fatalf("link github: %v", err)
	}
	if err := g.Link("acct-a", "google", "9"); err != nil {
		t.Fatalf("link google: %v", err)
	}
	if err := g.Unlink("acct-a", "google", "9"); err != nil {
		t.Fatalf("unlink google: %v", err)
	}
	snap := g.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	restored := newGraphAt(time.Hour, 8, clock)
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if owner, ok := restored.Owner("github", "42"); !ok || owner != "acct-a" {
		t.Fatalf("owner after restore = %q/%v, want acct-a/true", owner, ok)
	}
	if !restored.HasPassword("acct-a") {
		t.Fatal("password flag should survive restore")
	}
	entries := restored.QuarantineList()
	if len(entries) != 1 || entries[0].Subject != "9" {
		t.Fatalf("quarantine after restore = %+v, want single subject 9", entries)
	}
}

func TestRestoreRejectsUnknownVersion(t *testing.T) {
	g := newGraph(0, 0)
	if err := g.Restore(impl.GraphSnapshot{Version: 99}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("restore = %v, want ErrInvalidInput", err)
	}
}
