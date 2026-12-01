package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch55-go-vuln-02"
)

func newWithRoots(t *testing.T, roots ...string) *impl.PathVerdict {
	t.Helper()
	n := impl.NewNormalizer(impl.NormConfig{})
	if err := n.SetRoots(roots); err != nil {
		t.Fatalf("set roots: %v", err)
	}
	return n
}

func TestDecodeSingleAndDefaultRounds(t *testing.T) {
	n := impl.NewNormalizer(impl.NormConfig{})
	got, err := n.Decode("%41%42", 0)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got != "AB" {
		t.Fatalf("decoded = %q, want AB", got)
	}
	got, err = n.Decode("%2e", 0)
	if err != nil {
		t.Fatalf("decode dot: %v", err)
	}
	if got != "." {
		t.Fatalf("decoded = %q, want .", got)
	}
}

func TestDecodeTwoRounds(t *testing.T) {
	n := impl.NewNormalizer(impl.NormConfig{})
	got, err := n.Decode("%252e", 0)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got != "." {
		t.Fatalf("decoded = %q, want .", got)
	}
}

func TestDecodeStable(t *testing.T) {
	n := impl.NewNormalizer(impl.NormConfig{})
	got, err := n.Decode("/srv/www", 0)
	if err != nil || got != "/srv/www" {
		t.Fatalf("stable = %q, err=%v", got, err)
	}
	got, err = n.Decode("/srv/%41", 0)
	if err != nil || got != "/srv/A" {
		t.Fatalf("decoded = %q, err=%v", got, err)
	}
}

func TestDecodeInvalidEscape(t *testing.T) {
	n := impl.NewNormalizer(impl.NormConfig{})
	if _, err := n.Decode("%zz", 0); !errors.Is(err, impl.ErrInvalidEncoding) {
		t.Fatalf("bad hex: want ErrInvalidEncoding, got %v", err)
	}
	if _, err := n.Decode("/srv/%2", 0); !errors.Is(err, impl.ErrInvalidEncoding) {
		t.Fatalf("truncated escape: want ErrInvalidEncoding, got %v", err)
	}
}

func TestDecodeUnstable(t *testing.T) {
	n := impl.NewNormalizer(impl.NormConfig{})
	if _, err := n.Decode("%252e", 1); !errors.Is(err, impl.ErrUnstableEncoding) {
		t.Fatalf("unstable: want ErrUnstableEncoding, got %v", err)
	}
}

func TestNormalizeDots(t *testing.T) {
	n := impl.NewNormalizer(impl.NormConfig{})
	got, err := n.Normalize("/srv/www/a/./b")
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if got != "/srv/www/a/b" {
		t.Fatalf("normalized = %q", got)
	}
	got, err = n.Normalize("/srv//www/")
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if got != "/srv/www" {
		t.Fatalf("normalized = %q", got)
	}
}

func TestNormalizeBackslashes(t *testing.T) {
	n := impl.NewNormalizer(impl.NormConfig{})
	got, err := n.Normalize("/srv\\www\\app")
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if got != "/srv/www/app" {
		t.Fatalf("normalized = %q", got)
	}
	got, err = n.Normalize("/srv/www\\..\\etc")
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if got != "/srv/etc" {
		t.Fatalf("normalized = %q, want /srv/etc", got)
	}
}

func TestNormalizeRejectsRelative(t *testing.T) {
	n := impl.NewNormalizer(impl.NormConfig{})
	if _, err := n.Normalize(""); !errors.Is(err, impl.ErrInvalidPath) {
		t.Fatalf("empty: want ErrInvalidPath, got %v", err)
	}
	if _, err := n.Normalize("srv/www"); !errors.Is(err, impl.ErrNotAbsolute) {
		t.Fatalf("relative: want ErrNotAbsolute, got %v", err)
	}
}

func TestSegments(t *testing.T) {
	n := impl.NewNormalizer(impl.NormConfig{})
	got := n.Segments("/srv//www/a/")
	want := []string{"srv", "www", "a"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("segments = %v, want %v", got, want)
	}
	if segs := n.Segments("/"); len(segs) != 0 {
		t.Fatalf("root segments = %v, want empty", segs)
	}
}

func TestSetRootsNormalizes(t *testing.T) {
	n := impl.NewNormalizer(impl.NormConfig{})
	if err := n.SetRoots([]string{"/srv/www/", "/", "/srv/www", "/srv/./var"}); err != nil {
		t.Fatalf("set roots: %v", err)
	}
	want := []string{"/", "/srv/var", "/srv/www"}
	if got := n.Roots(); !reflect.DeepEqual(got, want) {
		t.Fatalf("roots = %v, want %v", got, want)
	}
	if err := n.SetRoots([]string{"relative"}); !errors.Is(err, impl.ErrInvalidRoot) {
		t.Fatalf("invalid root: want ErrInvalidRoot, got %v", err)
	}
	if got := n.Roots(); !reflect.DeepEqual(got, want) {
		t.Fatalf("roots changed after rejection: %v", got)
	}
}

func TestDecideInside(t *testing.T) {
	n := newWithRoots(t, "/srv/www")
	verdict, err := n.Decide("/srv/www", "/srv/www/app/x")
	if err != nil {
		t.Fatalf("decide: %v", err)
	}
	if verdict.Escaped {
		t.Fatalf("verdict = %+v, want inside", verdict)
	}
	if verdict.Root != "/srv/www" || verdict.Normalized != "/srv/www/app/x" {
		t.Fatalf("verdict = %+v", verdict)
	}
	want := []string{"srv", "www", "app", "x"}
	if !reflect.DeepEqual(verdict.Segments, want) {
		t.Fatalf("segments = %v, want %v", verdict.Segments, want)
	}
}

func TestDecideOutside(t *testing.T) {
	n := newWithRoots(t, "/srv/www")
	verdict, err := n.Decide("/srv/www", "/tmp/x")
	if err != nil {
		t.Fatalf("decide: %v", err)
	}
	if !verdict.Escaped || verdict.Normalized != "/tmp/x" {
		t.Fatalf("verdict = %+v, want escaped", verdict)
	}
	if n.Containment("/srv/www", "/tmp/x") {
		t.Fatal("containment reported true for outside path")
	}
	if !n.Containment("/srv/www", "/srv/www/a") {
		t.Fatal("containment reported false for inside path")
	}
}

func TestDecideRequiresRegisteredRoot(t *testing.T) {
	n := newWithRoots(t, "/srv/www")
	if _, err := n.Decide("/etc", "/etc/passwd"); !errors.Is(err, impl.ErrUnknownRoot) {
		t.Fatalf("unregistered root: want ErrUnknownRoot, got %v", err)
	}
	if _, err := n.Decide("/srv/www", "/srv/www/app"); err != nil {
		t.Fatalf("registered root: %v", err)
	}
}

func TestSnapshotRestore(t *testing.T) {
	n := newWithRoots(t, "/srv/www", "/var/www")
	snap, err := n.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Version != 1 {
		t.Fatalf("version = %d, want 1", snap.Version)
	}
	restored := impl.NewNormalizer(impl.NormConfig{})
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.Roots(); !reflect.DeepEqual(got, n.Roots()) {
		t.Fatalf("roots = %v, want %v", got, n.Roots())
	}
	if err := restored.Restore(impl.PathState{Version: 2}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("version 2: want ErrInvalidInput, got %v", err)
	}
	before := restored.Roots()
	bad := impl.PathState{Version: 1, Roots: []string{"relative"}}
	if err := restored.Restore(bad); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("bad root: want ErrInvalidInput, got %v", err)
	}
	if got := restored.Roots(); !reflect.DeepEqual(got, before) {
		t.Fatalf("roots changed after failed restore: %v", got)
	}
}

func TestStatsCounters(t *testing.T) {
	n := newWithRoots(t, "/srv/www")
	if _, err := n.Decide("/srv/www", "/srv/www/app/x"); err != nil {
		t.Fatalf("decide: %v", err)
	}
	if _, err := n.Decide("/srv/www", "/srv/www/app/x"); err != nil {
		t.Fatalf("decide again: %v", err)
	}
	if _, err := n.Decide("/srv/www", "/tmp/x"); err != nil {
		t.Fatalf("decide outside: %v", err)
	}
	stats := n.Stats()
	if stats.Decisions != 3 || stats.Escapes != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if stats.CacheHits < 1 || stats.CacheMisses < 2 {
		t.Fatalf("cache stats = %+v", stats)
	}
	if stats.Normalizes < 1 {
		t.Fatalf("normalizes = %d, want >= 1", stats.Normalizes)
	}
}
