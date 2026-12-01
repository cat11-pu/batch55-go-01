package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-vuln-09"
)

var pngHeader = []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D, 'I', 'H', 'D', 'R'}
var jpegHeader = []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01}

func TestResolveBasicPng(t *testing.T) {
	r := impl.NewResolver([]string{"png", ".jpg"})
	info, err := r.Resolve("photo.PNG")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if info.Ext != "png" || info.Stem != "photo" || info.Base != "photo.PNG" || !info.Allowed {
		t.Fatalf("info = %+v", info)
	}
	stats := r.Stats()
	if stats.Resolved != 1 || stats.AllowCount != 2 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestResolveRejectsDisallowedExt(t *testing.T) {
	r := impl.NewResolver([]string{"png"})
	if _, err := r.Resolve("notes.txt"); !errors.Is(err, impl.ErrExtNotAllowed) {
		t.Fatalf("want ErrExtNotAllowed, got %v", err)
	}
	if got := r.Stats().Rejected; got != 1 {
		t.Fatalf("rejected = %d, want 1", got)
	}
}

func TestResolveRejectsEmptyAndExtensionless(t *testing.T) {
	r := impl.NewResolver([]string{"png"})
	if _, err := r.Resolve(""); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("blank name: want ErrInvalidInput, got %v", err)
	}
	if _, err := r.Resolve("README"); !errors.Is(err, impl.ErrEmptyExt) {
		t.Fatalf("no dot: want ErrEmptyExt, got %v", err)
	}
}

func TestResolveStripsDirectory(t *testing.T) {
	r := impl.NewResolver([]string{"png"})
	info, err := r.Resolve("upload/2024/photo.png")
	if err != nil {
		t.Fatalf("slash path: %v", err)
	}
	if info.Base != "photo.png" || info.Stem != "photo" || info.Ext != "png" {
		t.Fatalf("slash path info = %+v", info)
	}
	info, err = r.Resolve(`upload\2024\photo.png`)
	if err != nil {
		t.Fatalf("backslash path: %v", err)
	}
	if info.Base != "photo.png" || info.Ext != "png" {
		t.Fatalf("backslash path info = %+v", info)
	}
}

func TestExtAndStemHelpers(t *testing.T) {
	r := impl.NewResolver([]string{"jpg"})
	if got := r.Ext("photo.JPG"); got != "jpg" {
		t.Fatalf("ext = %q, want jpg", got)
	}
	if got := r.Stem("photo.JPG"); got != "photo" {
		t.Fatalf("stem = %q, want photo", got)
	}
	if got := r.Ext("README"); got != "" {
		t.Fatalf("ext of extensionless = %q, want empty", got)
	}
}

func TestAllowIsIdempotent(t *testing.T) {
	r := impl.NewResolver(nil)
	if err := r.Allow("webp"); err != nil {
		t.Fatalf("allow webp: %v", err)
	}
	if err := r.Allow(".WEBP"); err != nil {
		t.Fatalf("allow .WEBP: %v", err)
	}
	if err := r.Allow("webp"); err != nil {
		t.Fatalf("allow webp again: %v", err)
	}
	if got := r.Stats().AllowCount; got != 1 {
		t.Fatalf("allow count = %d, want 1", got)
	}
	if _, err := r.Resolve("shot.webp"); err != nil {
		t.Fatalf("resolve after allow: %v", err)
	}
}

func TestAllowRejectsInvalidExt(t *testing.T) {
	r := impl.NewResolver(nil)
	if err := r.Allow(""); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty: want ErrInvalidInput, got %v", err)
	}
	if err := r.Allow("p-ng"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("dash: want ErrInvalidInput, got %v", err)
	}
	if err := r.Allow("p ng"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("space: want ErrInvalidInput, got %v", err)
	}
}

func TestSniffPng(t *testing.T) {
	r := impl.NewResolver([]string{"png"})
	kind, err := r.Sniff(pngHeader)
	if err != nil {
		t.Fatalf("sniff png: %v", err)
	}
	if kind != "png" {
		t.Fatalf("kind = %q, want png", kind)
	}
}

func TestSniffJpeg(t *testing.T) {
	r := impl.NewResolver([]string{"jpg"})
	kind, err := r.Sniff(jpegHeader)
	if err != nil {
		t.Fatalf("sniff jpeg: %v", err)
	}
	if kind != "jpg" {
		t.Fatalf("kind = %q, want jpg", kind)
	}
}

func TestSniffHtmlFragment(t *testing.T) {
	r := impl.NewResolver([]string{"html"})
	kind, err := r.Sniff([]byte("<script>alert(1)</script>"))
	if err != nil {
		t.Fatalf("sniff script: %v", err)
	}
	if kind != "html" {
		t.Fatalf("script kind = %q, want html", kind)
	}
	kind, err = r.Sniff([]byte("  <!DOCTYPE html><html></html>"))
	if err != nil {
		t.Fatalf("sniff doctype: %v", err)
	}
	if kind != "html" {
		t.Fatalf("doctype kind = %q, want html", kind)
	}
}

func TestSniffRejectsUnknownAndEmpty(t *testing.T) {
	r := impl.NewResolver([]string{"png"})
	if _, err := r.Sniff(nil); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty head: want ErrInvalidInput, got %v", err)
	}
	if _, err := r.Sniff([]byte{0x00, 0x01, 0x02, 0x03}); !errors.Is(err, impl.ErrUnsupportedType) {
		t.Fatalf("unknown head: want ErrUnsupportedType, got %v", err)
	}
}

func TestCrossCheckAcceptsMatchingImage(t *testing.T) {
	r := impl.NewResolver([]string{"png", "jpg", "jpeg"})
	if err := r.CrossCheck("photo.png", pngHeader); err != nil {
		t.Fatalf("png pair: %v", err)
	}
	if err := r.CrossCheck("photo.jpeg", jpegHeader); err != nil {
		t.Fatalf("jpeg alias pair: %v", err)
	}
	if got := r.Stats().Resolved; got != 2 {
		t.Fatalf("resolved = %d, want 2", got)
	}
}

func TestCrossCheckRejectsUnknownHead(t *testing.T) {
	r := impl.NewResolver([]string{"png"})
	if err := r.CrossCheck("photo.png", []byte{0x00, 0x01, 0x02, 0x03}); !errors.Is(err, impl.ErrUnsupportedType) {
		t.Fatalf("want ErrUnsupportedType, got %v", err)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	r := impl.NewResolver([]string{"png"})
	if _, err := r.Resolve("photo.png"); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	snap, err := r.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if snap.Version != 1 || len(snap.Allow) != 1 || snap.Allow[0] != "png" {
		t.Fatalf("snapshot = %+v", snap)
	}
	restored := impl.NewResolver(nil)
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	info, err := restored.Resolve("photo.png")
	if err != nil {
		t.Fatalf("resolve after restore: %v", err)
	}
	if !info.Allowed || info.Ext != "png" {
		t.Fatalf("info after restore = %+v", info)
	}
	if got := restored.Stats().Resolved; got != 2 {
		t.Fatalf("resolved after restore = %d, want 2", got)
	}
}

func TestRestoreRejectsUnknownVersion(t *testing.T) {
	r := impl.NewResolver([]string{"png"})
	if err := r.Restore(impl.NameState{Version: 9, Allow: []string{"png"}}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}
