package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-sys-27"
)

const (
	testSelinuxAttr = "security.selinux"
	testCapAttr     = "security.capability"
)

func newLoadedGuard(t *testing.T, key string, protected ...string) *impl.EvmXattrGuard {
	t.Helper()
	g := impl.NewEvmXattrGuard()
	if err := g.SetProtected(protected); err != nil {
		t.Fatalf("set protected: %v", err)
	}
	if err := g.LoadKey([]byte(key)); err != nil {
		t.Fatalf("load key: %v", err)
	}
	return g
}

func testAttrs(kv ...string) map[string][]byte {
	attrs := map[string][]byte{}
	for i := 0; i+1 < len(kv); i += 2 {
		attrs[kv[i]] = []byte(kv[i+1])
	}
	return attrs
}

func TestSetProtectedSortsAndDedupes(t *testing.T) {
	g := impl.NewEvmXattrGuard()
	if err := g.SetProtected([]string{testCapAttr, " " + testSelinuxAttr + " ", testSelinuxAttr}); err != nil {
		t.Fatalf("set protected: %v", err)
	}
	got := g.Protected()
	if len(got) != 2 || got[0] != testCapAttr || got[1] != testSelinuxAttr {
		t.Fatalf("protected = %v", got)
	}
	got[0] = "mutated"
	if again := g.Protected(); again[0] != testCapAttr {
		t.Fatalf("protected slice was not copied: %v", again)
	}
}

func TestSetProtectedRejectsEmpty(t *testing.T) {
	g := impl.NewEvmXattrGuard()
	if err := g.SetProtected(nil); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("nil list: want ErrInvalidInput, got %v", err)
	}
	if err := g.SetProtected([]string{"  "}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("blank name: want ErrInvalidInput, got %v", err)
	}
	if got := len(g.Protected()); got != 0 {
		t.Fatalf("protected = %d, want 0", got)
	}
}

func TestMarkRequiresKey(t *testing.T) {
	g := impl.NewEvmXattrGuard()
	_, err := g.Mark("file-1", testAttrs(testSelinuxAttr, "label"))
	if !errors.Is(err, impl.ErrNoKey) {
		t.Fatalf("want ErrNoKey, got %v", err)
	}
	if got := g.KeyState(); got != impl.KeyUnloaded {
		t.Fatalf("key state = %q, want unloaded", got)
	}
	if got := len(g.Files()); got != 0 {
		t.Fatalf("files = %d, want 0", got)
	}
}

func TestLoadKeyValidates(t *testing.T) {
	g := impl.NewEvmXattrGuard()
	if err := g.LoadKey(nil); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty key: want ErrInvalidInput, got %v", err)
	}
	if err := g.LoadKey([]byte("key-1")); err != nil {
		t.Fatalf("load key: %v", err)
	}
	if got := g.KeyState(); got != impl.KeyLoaded {
		t.Fatalf("key state = %q, want loaded", got)
	}
	if err := g.LoadKey([]byte("key-2")); !errors.Is(err, impl.ErrKeyLoaded) {
		t.Fatalf("second load: want ErrKeyLoaded, got %v", err)
	}
	if err := g.BeginRotation(nil); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty next key: want ErrInvalidInput, got %v", err)
	}
}

func TestMarkAndVerifyValid(t *testing.T) {
	g := newLoadedGuard(t, "key-1", testSelinuxAttr)
	mac, err := g.Mark("file-1", testAttrs(testSelinuxAttr, "label-a", "user.note", "note"))
	if err != nil {
		t.Fatalf("mark: %v", err)
	}
	if mac == "" {
		t.Fatal("mac should not be empty")
	}
	verdict, err := g.Verify("file-1")
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if verdict != impl.VerdictValid {
		t.Fatalf("verdict = %q, want valid", verdict)
	}
	stats := g.Stats()
	if stats.Valid != 1 || stats.Marks != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if files := g.Files(); len(files) != 1 || files[0] != "file-1" {
		t.Fatalf("files = %v", files)
	}
}

func TestVerifyDetectsTamperedProtectedAttr(t *testing.T) {
	g := newLoadedGuard(t, "key-1", testSelinuxAttr)
	if _, err := g.Mark("file-2", testAttrs(testSelinuxAttr, "label-a")); err != nil {
		t.Fatalf("mark: %v", err)
	}
	if err := g.SetAttrs("file-2", testAttrs(testSelinuxAttr, "label-b")); err != nil {
		t.Fatalf("set attrs: %v", err)
	}
	verdict, err := g.Verify("file-2")
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if verdict != impl.VerdictInvalid {
		t.Fatalf("verdict = %q, want invalid", verdict)
	}
	if got := g.Stats().Invalid; got != 1 {
		t.Fatalf("invalid count = %d, want 1", got)
	}
	if _, err := g.Mark("file-2", testAttrs(testSelinuxAttr, "label-b")); err != nil {
		t.Fatalf("re-mark: %v", err)
	}
	if verdict, _ := g.Verify("file-2"); verdict != impl.VerdictValid {
		t.Fatalf("verdict after re-mark = %q, want valid", verdict)
	}
}

func TestMarkIgnoresUnprotectedChanges(t *testing.T) {
	g := newLoadedGuard(t, "key-1", testSelinuxAttr)
	if _, err := g.Mark("file-3", testAttrs(testSelinuxAttr, "label-a", "user.note", "note-1")); err != nil {
		t.Fatalf("mark: %v", err)
	}
	if err := g.SetAttrs("file-3", testAttrs(testSelinuxAttr, "label-a", "user.note", "note-2")); err != nil {
		t.Fatalf("set attrs: %v", err)
	}
	verdict, err := g.Verify("file-3")
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if verdict != impl.VerdictValid {
		t.Fatalf("verdict = %q, want valid", verdict)
	}
}

func TestVerifyUnprotectedFile(t *testing.T) {
	g := newLoadedGuard(t, "key-1", testSelinuxAttr)
	verdict, err := g.Verify("file-missing")
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if verdict != impl.VerdictUnprotected {
		t.Fatalf("verdict = %q, want unprotected", verdict)
	}
	if got := g.Stats().Unprotected; got != 1 {
		t.Fatalf("unprotected count = %d, want 1", got)
	}
}

func TestBeginRotationRequiresKey(t *testing.T) {
	g := impl.NewEvmXattrGuard()
	if err := g.BeginRotation([]byte("key-next")); !errors.Is(err, impl.ErrNoKey) {
		t.Fatalf("unloaded rotation: want ErrNoKey, got %v", err)
	}
	if err := g.LoadKey([]byte("key-1")); err != nil {
		t.Fatalf("load key: %v", err)
	}
	if err := g.BeginRotation([]byte("key-2")); err != nil {
		t.Fatalf("begin rotation: %v", err)
	}
	if got := g.KeyState(); got != impl.KeyRotating {
		t.Fatalf("key state = %q, want rotating", got)
	}
	if err := g.BeginRotation([]byte("key-3")); !errors.Is(err, impl.ErrRotationActive) {
		t.Fatalf("second rotation: want ErrRotationActive, got %v", err)
	}
}

func TestBeginRotationSignsNewMarks(t *testing.T) {
	g := newLoadedGuard(t, "key-old", testSelinuxAttr)
	if err := g.BeginRotation([]byte("key-new")); err != nil {
		t.Fatalf("begin rotation: %v", err)
	}
	if _, err := g.Mark("file-4", testAttrs(testSelinuxAttr, "label-a")); err != nil {
		t.Fatalf("mark: %v", err)
	}
	verdict, err := g.Verify("file-4")
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if verdict != impl.VerdictValid {
		t.Fatalf("verdict = %q, want valid", verdict)
	}
	if got := g.Stats().Rotations; got != 1 {
		t.Fatalf("rotations = %d, want 1", got)
	}
}

func TestEndRotationReturnsLoaded(t *testing.T) {
	g := newLoadedGuard(t, "key-old", testSelinuxAttr)
	if err := g.BeginRotation([]byte("key-new")); err != nil {
		t.Fatalf("begin rotation: %v", err)
	}
	if err := g.EndRotation(); err != nil {
		t.Fatalf("end rotation: %v", err)
	}
	if got := g.KeyState(); got != impl.KeyLoaded {
		t.Fatalf("key state = %q, want loaded", got)
	}
	if err := g.EndRotation(); !errors.Is(err, impl.ErrNoRotation) {
		t.Fatalf("second end: want ErrNoRotation, got %v", err)
	}
	if _, err := g.Mark("file-5", testAttrs(testSelinuxAttr, "label-a")); err != nil {
		t.Fatalf("mark: %v", err)
	}
	if verdict, _ := g.Verify("file-5"); verdict != impl.VerdictValid {
		t.Fatalf("verdict = %q, want valid", verdict)
	}
}

func TestMarkOverwritesExisting(t *testing.T) {
	g := newLoadedGuard(t, "key-1", testSelinuxAttr)
	if _, err := g.Mark("file-6", testAttrs(testSelinuxAttr, "label-a")); err != nil {
		t.Fatalf("first mark: %v", err)
	}
	if err := g.SetAttrs("file-6", testAttrs(testSelinuxAttr, "label-b")); err != nil {
		t.Fatalf("set attrs: %v", err)
	}
	if verdict, _ := g.Verify("file-6"); verdict != impl.VerdictInvalid {
		t.Fatalf("verdict before re-mark = %q, want invalid", verdict)
	}
	if _, err := g.Mark("file-6", testAttrs(testSelinuxAttr, "label-b")); err != nil {
		t.Fatalf("second mark: %v", err)
	}
	if verdict, _ := g.Verify("file-6"); verdict != impl.VerdictValid {
		t.Fatalf("verdict after re-mark = %q, want valid", verdict)
	}
	if got := g.Stats().Marks; got != 1 {
		t.Fatalf("marks = %d, want 1", got)
	}
}

func TestSetAttrsAndRemoveErrors(t *testing.T) {
	g := newLoadedGuard(t, "key-1", testSelinuxAttr)
	if err := g.SetAttrs("missing", testAttrs(testSelinuxAttr, "label")); !errors.Is(err, impl.ErrUnknownMark) {
		t.Fatalf("unknown mark: want ErrUnknownMark, got %v", err)
	}
	if err := g.Remove(""); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty path: want ErrInvalidInput, got %v", err)
	}
	if _, err := g.Mark("file-7", testAttrs(testSelinuxAttr, "label")); err != nil {
		t.Fatalf("mark: %v", err)
	}
	if err := g.Remove("file-7"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if got := len(g.Files()); got != 0 {
		t.Fatalf("files = %d, want 0", got)
	}
	if verdict, _ := g.Verify("file-7"); verdict != impl.VerdictUnprotected {
		t.Fatalf("verdict after remove = %q, want unprotected", verdict)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	g := newLoadedGuard(t, "key-1", testSelinuxAttr, testCapAttr)
	if _, err := g.Mark("file-a", testAttrs(testSelinuxAttr, "label-a", testCapAttr, "cap-a")); err != nil {
		t.Fatalf("mark file-a: %v", err)
	}
	if _, err := g.Mark("file-b", testAttrs(testSelinuxAttr, "label-b")); err != nil {
		t.Fatalf("mark file-b: %v", err)
	}
	snap := g.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	restored := impl.NewEvmXattrGuard()
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.KeyState(); got != impl.KeyLoaded {
		t.Fatalf("restored state = %q, want loaded", got)
	}
	protected := restored.Protected()
	if len(protected) != 2 || protected[0] != testCapAttr || protected[1] != testSelinuxAttr {
		t.Fatalf("restored protected = %v", protected)
	}
	files := restored.Files()
	if len(files) != 2 || files[0] != "file-a" || files[1] != "file-b" {
		t.Fatalf("restored files = %v", files)
	}
	if verdict, _ := restored.Verify("file-a"); verdict != impl.VerdictValid {
		t.Fatalf("restored verdict = %q, want valid", verdict)
	}
}

func TestRestoreRejectsBadVersion(t *testing.T) {
	g := impl.NewEvmXattrGuard()
	if err := g.Restore(impl.GuardSnapshot{Version: 2}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("version 2: want ErrInvalidInput, got %v", err)
	}
	if err := g.Restore(impl.GuardSnapshot{}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("version 0: want ErrInvalidInput, got %v", err)
	}
	if got := g.KeyState(); got != impl.KeyUnloaded {
		t.Fatalf("key state after failed restore = %q, want unloaded", got)
	}
}
