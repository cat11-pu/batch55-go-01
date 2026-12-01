package task

import (
	"errors"
	"fmt"
	"testing"

	impl "gsb/batch55-go-vuln-04"
)

func mustPolicy(t *testing.T, text string) *impl.PolicyCheck {
	t.Helper()
	p, err := impl.NewPolicy(text, impl.Origin{Scheme: "https", Host: "app.example"})
	if err != nil {
		t.Fatalf("new policy %q: %v", text, err)
	}
	return p
}

func equalStrings(got, want []string) bool {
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

func TestDirectiveKeepsSourceListOrder(t *testing.T) {
	p := mustPolicy(t, "script-src 'unsafe-inline' https://cdn.example; style-src https://css.example")
	got := p.Directive("script-src")
	want := []string{"'unsafe-inline'", "https://cdn.example"}
	if !equalStrings(got, want) {
		t.Fatalf("want %v, got %v", want, got)
	}
}

func TestDuplicateDirectiveKeepsFirstOccurrence(t *testing.T) {
	p := mustPolicy(t, "script-src https://first.example; script-src https://second.example")
	got := p.Directive("script-src")
	want := []string{"https://first.example"}
	if !equalStrings(got, want) {
		t.Fatalf("want %v, got %v", want, got)
	}
}

func TestDirectivesSorted(t *testing.T) {
	p := mustPolicy(t, "script-src https://a.example; default-src https://b.example; IMG-SRC https://c.example")
	got := p.Directives()
	want := []string{"default-src", "img-src", "script-src"}
	if !equalStrings(got, want) {
		t.Fatalf("want %v, got %v", want, got)
	}
}

func TestEffectiveFallsBackToDefaultSrc(t *testing.T) {
	p := mustPolicy(t, "default-src https://cdn.example")
	name, srcs, err := p.Effective("style-src")
	if err != nil {
		t.Fatalf("effective: %v", err)
	}
	if name != "default-src" {
		t.Fatalf("want default-src, got %q", name)
	}
	if !equalStrings(srcs, []string{"https://cdn.example"}) {
		t.Fatalf("want [https://cdn.example], got %v", srcs)
	}
}

func TestEffectiveOwnDirectiveWins(t *testing.T) {
	p := mustPolicy(t, "default-src https://cdn.example; script-src https://script.example")
	name, srcs, err := p.Effective("script-src")
	if err != nil {
		t.Fatalf("effective: %v", err)
	}
	if name != "script-src" {
		t.Fatalf("want script-src, got %q", name)
	}
	if !equalStrings(srcs, []string{"https://script.example"}) {
		t.Fatalf("want [https://script.example], got %v", srcs)
	}
	noDefault := mustPolicy(t, "script-src https://script.example")
	if _, _, err := noDefault.Effective("font-src"); !errors.Is(err, impl.ErrDirectiveMissing) {
		t.Fatalf("want ErrDirectiveMissing for font-src, got %v", err)
	}
}

func TestMissingListsUndefinedDirectives(t *testing.T) {
	p := mustPolicy(t, "script-src 'unsafe-inline'")
	got := p.Missing()
	want := []string{"connect-src", "img-src", "style-src"}
	if !equalStrings(got, want) {
		t.Fatalf("want %v, got %v", want, got)
	}
}

func TestAllowMatchesSchemeAndHost(t *testing.T) {
	p := mustPolicy(t, "script-src https://cdn.example")
	ok, err := p.Allow(impl.Script, "https://cdn.example/lib/app.js", "")
	if err != nil || !ok {
		t.Fatalf("want allow, got ok=%v err=%v", ok, err)
	}
	ok, err = p.Allow(impl.Script, "http://cdn.example/lib/app.js", "")
	if err != nil {
		t.Fatalf("allow http: %v", err)
	}
	if ok {
		t.Fatal("http must not match an https source")
	}
	ok, err = p.Allow(impl.Script, "https://evil.example/lib/app.js", "")
	if err != nil {
		t.Fatalf("allow evil: %v", err)
	}
	if ok {
		t.Fatal("foreign host must not be allowed")
	}
}

func TestAllowRequiresExplicitPort(t *testing.T) {
	p := mustPolicy(t, "script-src https://cdn.example:8443")
	ok, err := p.Allow(impl.Script, "https://cdn.example:8443/a.js", "")
	if err != nil || !ok {
		t.Fatalf("want allow on 8443, got ok=%v err=%v", ok, err)
	}
	ok, err = p.Allow(impl.Script, "https://cdn.example/a.js", "")
	if err != nil {
		t.Fatalf("allow default port: %v", err)
	}
	if ok {
		t.Fatal("source with explicit port must not match default port")
	}
}

func TestAllowWildcardHostMatchesSubdomain(t *testing.T) {
	p := mustPolicy(t, "script-src *.example.com")
	ok, err := p.Allow(impl.Script, "https://assets.example.com/a.js", "")
	if err != nil || !ok {
		t.Fatalf("want allow subdomain, got ok=%v err=%v", ok, err)
	}
	ok, err = p.Allow(impl.Script, "https://example.org/a.js", "")
	if err != nil {
		t.Fatalf("allow foreign: %v", err)
	}
	if ok {
		t.Fatal("foreign host must not match *.example.com")
	}
}

func TestAllowSchemeOnlySource(t *testing.T) {
	p := mustPolicy(t, "script-src https:")
	ok, err := p.Allow(impl.Script, "https://anyhost.example/a.js", "")
	if err != nil || !ok {
		t.Fatalf("want allow any https host, got ok=%v err=%v", ok, err)
	}
	ok, err = p.Allow(impl.Script, "http://anyhost.example/a.js", "")
	if err != nil {
		t.Fatalf("allow http: %v", err)
	}
	if ok {
		t.Fatal("http must not match https: source")
	}
}

func TestAllowNonceOnlyWhenTokenPresent(t *testing.T) {
	p := mustPolicy(t, "script-src 'nonce-abc123'")
	ok, err := p.Allow(impl.Script, "https://cdn.example/inline.js", "abc123")
	if err != nil || !ok {
		t.Fatalf("want allow matching nonce, got ok=%v err=%v", ok, err)
	}
	ok, err = p.Allow(impl.Script, "https://cdn.example/inline.js", "abc124")
	if err != nil {
		t.Fatalf("allow wrong nonce: %v", err)
	}
	if ok {
		t.Fatal("mismatched nonce must be denied")
	}
	p2 := mustPolicy(t, "script-src https://other.example")
	ok, err = p2.Allow(impl.Script, "https://cdn.example/inline.js", "abc123")
	if err != nil {
		t.Fatalf("allow nonce without token: %v", err)
	}
	if ok {
		t.Fatal("nonce must be ignored when the source list has no nonce token")
	}
}

func TestUpdateReplacesPolicyAndClearsCache(t *testing.T) {
	p := mustPolicy(t, "script-src https://cdn.example")
	if ok, err := p.Allow(impl.Script, "https://cdn.example/a.js", ""); err != nil || !ok {
		t.Fatalf("first allow: ok=%v err=%v", ok, err)
	}
	if err := p.Update("script-src https://other.example"); err != nil {
		t.Fatalf("update: %v", err)
	}
	ok, err := p.Allow(impl.Script, "https://cdn.example/a.js", "")
	if err != nil {
		t.Fatalf("allow after update: %v", err)
	}
	if ok {
		t.Fatal("cached verdict must be dropped by Update")
	}
	if st := p.Stats(); st.Version != 2 {
		t.Fatalf("want version 2 after one update, got %d", st.Version)
	}
}

func TestCacheEvincesOldestBeyondCapacity(t *testing.T) {
	p := mustPolicy(t, "script-src https://cdn.example")
	for i := 0; i < 300; i++ {
		resource := fmt.Sprintf("https://cdn.example/r/%03d.js", i)
		ok, err := p.Allow(impl.Script, resource, "")
		if err != nil || !ok {
			t.Fatalf("allow %s: ok=%v err=%v", resource, ok, err)
		}
	}
	st := p.Stats()
	if st.Evaluations != 300 || st.Misses != 300 {
		t.Fatalf("want 300 evaluations and misses, got %d/%d", st.Evaluations, st.Misses)
	}
	if st.Evictions != 44 {
		t.Fatalf("want 44 evictions beyond 256 entries, got %d", st.Evictions)
	}
	if ok, err := p.Allow(impl.Script, "https://cdn.example/r/299.js", ""); err != nil || !ok {
		t.Fatalf("replay newest: ok=%v err=%v", ok, err)
	}
	if st := p.Stats(); st.Hits != 1 {
		t.Fatalf("want one cache hit, got %d", st.Hits)
	}
}

func TestStatsCountsDenials(t *testing.T) {
	p := mustPolicy(t, "script-src https://cdn.example")
	if ok, err := p.Allow(impl.Script, "https://evil.example/a.js", ""); err != nil || ok {
		t.Fatalf("want deny, got ok=%v err=%v", ok, err)
	}
	st := p.Stats()
	if st.Denials != 1 {
		t.Fatalf("want one denial, got %d", st.Denials)
	}
	if _, err := p.Allow(impl.Script, "not-a-url", ""); !errors.Is(err, impl.ErrInvalidResource) {
		t.Fatalf("want ErrInvalidResource, got %v", err)
	}
}

func TestSnapshotRestoreKeepsDecisions(t *testing.T) {
	p := mustPolicy(t, "script-src https://cdn.example")
	snap, err := p.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Version != 1 {
		t.Fatalf("want snapshot version 1, got %d", snap.Version)
	}
	if snap.Policy != "script-src https://cdn.example" {
		t.Fatalf("want stored policy text, got %q", snap.Policy)
	}
	if err := p.Update("script-src https://blocked.example"); err != nil {
		t.Fatalf("update: %v", err)
	}
	if err := p.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	ok, err := p.Allow(impl.Script, "https://cdn.example/a.js", "")
	if err != nil || !ok {
		t.Fatalf("after restore want allow, got ok=%v err=%v", ok, err)
	}
	other, err := impl.NewPolicy("script-src https://cdn.example", impl.Origin{Scheme: "https", Host: "other.example"})
	if err != nil {
		t.Fatalf("second policy: %v", err)
	}
	if err := other.Restore(snap); !errors.Is(err, impl.ErrStateMismatch) {
		t.Fatalf("want ErrStateMismatch for foreign origin, got %v", err)
	}
}
