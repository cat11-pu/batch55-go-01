package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-sys-15"
)

func quotaUser(t *testing.T, l *impl.QuotaLedger, user string, spec impl.QuotaSpec) {
	t.Helper()
	if err := l.SetUserQuota(user, spec); err != nil {
		t.Fatalf("set user quota %s: %v", user, err)
	}
}

func TestNewQuotaLedgerEmpty(t *testing.T) {
	l := impl.NewQuotaLedger(100)
	u := l.Usage("alice", "staff")
	if u.Blocks != 0 || u.Files != 0 {
		t.Fatalf("usage = %+v, want zero", u)
	}
	if got := len(l.Files("alice", "staff")); got != 0 {
		t.Fatalf("files = %d, want 0", got)
	}
	st := l.Stats()
	if st.Users != 0 || st.Groups != 0 || st.Files != 0 || st.Blocks != 0 || st.Rejected != 0 {
		t.Fatalf("stats = %+v, want zero", st)
	}
	if snap := l.Snapshot(); snap.Version != 1 || snap.DefaultGrace != 100 {
		t.Fatalf("snapshot = %+v, want version 1 grace 100", snap)
	}
}

func TestSetUserQuotaValidation(t *testing.T) {
	l := impl.NewQuotaLedger(100)
	if err := l.SetUserQuota("alice", impl.QuotaSpec{BlockSoft: -1}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("negative soft: want ErrInvalidInput, got %v", err)
	}
	if err := l.SetUserQuota("alice", impl.QuotaSpec{BlockSoft: 20, BlockHard: 10}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("soft above hard: want ErrInvalidInput, got %v", err)
	}
	if err := l.SetUserQuota("alice", impl.QuotaSpec{Grace: -5}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("negative grace: want ErrInvalidInput, got %v", err)
	}
	if _, ok := l.UserQuota("alice"); ok {
		t.Fatal("quota should not be stored after rejected input")
	}
	quotaUser(t, l, "alice", impl.QuotaSpec{BlockSoft: 10, BlockHard: 20, InodeHard: 5})
	spec, ok := l.UserQuota("alice")
	if !ok {
		t.Fatal("user quota missing")
	}
	if spec.BlockHard != 20 || spec.InodeHard != 5 {
		t.Fatalf("quota = %+v", spec)
	}
	if got := l.Stats().Users; got != 1 {
		t.Fatalf("stats users = %d, want 1", got)
	}
}

func TestSetGroupQuotaValidationAndLookup(t *testing.T) {
	l := impl.NewQuotaLedger(100)
	if err := l.SetGroupQuota("", impl.QuotaSpec{BlockHard: 10}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty group: want ErrInvalidInput, got %v", err)
	}
	if err := l.SetGroupQuota("staff", impl.QuotaSpec{InodeSoft: 20, InodeHard: 10}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("inode soft above hard: want ErrInvalidInput, got %v", err)
	}
	if err := l.SetGroupQuota("staff", impl.QuotaSpec{BlockHard: 30}); err != nil {
		t.Fatalf("set group quota: %v", err)
	}
	spec, ok := l.GroupQuota("staff")
	if !ok || spec.BlockHard != 30 {
		t.Fatalf("group quota = %+v ok=%v", spec, ok)
	}
	if _, ok := l.GroupQuota("missing"); ok {
		t.Fatal("missing group quota should not exist")
	}
	if got := l.Stats().Groups; got != 1 {
		t.Fatalf("stats groups = %d, want 1", got)
	}
}

func TestWriteNewFileAccounts(t *testing.T) {
	l := impl.NewQuotaLedger(100)
	quotaUser(t, l, "alice", impl.QuotaSpec{BlockSoft: 100, BlockHard: 1000, InodeSoft: 10, InodeHard: 100})
	if err := l.Write("alice", "staff", "/data/a", 10, 0); err != nil {
		t.Fatalf("write: %v", err)
	}
	u := l.Usage("alice", "staff")
	if u.Blocks != 10 || u.Files != 1 {
		t.Fatalf("usage = %+v, want blocks 10 files 1", u)
	}
	if size, ok := l.FileSize("alice", "staff", "/data/a"); !ok || size != 10 {
		t.Fatalf("file size = %d ok=%v, want 10", size, ok)
	}
	files := l.Files("alice", "staff")
	if len(files) != 1 || files[0] != "/data/a" {
		t.Fatalf("files = %v", files)
	}
	st := l.Stats()
	if st.Files != 1 || st.Blocks != 10 {
		t.Fatalf("stats = %+v", st)
	}
}

func TestWriteAppendKeepsInodeCount(t *testing.T) {
	l := impl.NewQuotaLedger(100)
	quotaUser(t, l, "alice", impl.QuotaSpec{BlockHard: 1000, InodeHard: 100})
	if err := l.Write("alice", "staff", "/data/a", 10, 0); err != nil {
		t.Fatalf("first write: %v", err)
	}
	if err := l.Write("alice", "staff", "/data/a", 5, 1); err != nil {
		t.Fatalf("append: %v", err)
	}
	u := l.Usage("alice", "staff")
	if u.Blocks != 15 || u.Files != 1 {
		t.Fatalf("usage = %+v, want blocks 15 files 1", u)
	}
	if size, ok := l.FileSize("alice", "staff", "/data/a"); !ok || size != 15 {
		t.Fatalf("file size = %d ok=%v, want 15", size, ok)
	}
}

func TestHardBlockLimitRejectedAtomically(t *testing.T) {
	l := impl.NewQuotaLedger(100)
	quotaUser(t, l, "alice", impl.QuotaSpec{BlockHard: 100})
	if err := l.Write("alice", "staff", "/data/a", 60, 0); err != nil {
		t.Fatalf("first write: %v", err)
	}
	if err := l.Write("alice", "staff", "/data/a", 50, 1); !errors.Is(err, impl.ErrBlockHardLimit) {
		t.Fatalf("over hard: want ErrBlockHardLimit, got %v", err)
	}
	u := l.Usage("alice", "staff")
	if u.Blocks != 60 || u.Files != 1 {
		t.Fatalf("usage after reject = %+v, want blocks 60 files 1", u)
	}
	if size, ok := l.FileSize("alice", "staff", "/data/a"); !ok || size != 60 {
		t.Fatalf("file size after reject = %d ok=%v, want 60", size, ok)
	}
	if got := l.Stats().Rejected; got != 1 {
		t.Fatalf("rejected = %d, want 1", got)
	}
}

func TestHardInodeLimitRejected(t *testing.T) {
	l := impl.NewQuotaLedger(100)
	quotaUser(t, l, "alice", impl.QuotaSpec{InodeHard: 2})
	if err := l.Write("alice", "staff", "/data/a", 1, 0); err != nil {
		t.Fatalf("write a: %v", err)
	}
	if err := l.Write("alice", "staff", "/data/b", 1, 1); err != nil {
		t.Fatalf("write b: %v", err)
	}
	if err := l.Write("alice", "staff", "/data/c", 1, 2); !errors.Is(err, impl.ErrInodeHardLimit) {
		t.Fatalf("third file: want ErrInodeHardLimit, got %v", err)
	}
	if got := len(l.Files("alice", "staff")); got != 2 {
		t.Fatalf("files = %d, want 2", got)
	}
	if got := l.Usage("alice", "staff").Files; got != 2 {
		t.Fatalf("usage files = %d, want 2", got)
	}
}

func TestGroupQuotaAloneRejects(t *testing.T) {
	l := impl.NewQuotaLedger(100)
	if err := l.SetGroupQuota("staff", impl.QuotaSpec{BlockHard: 50}); err != nil {
		t.Fatalf("set group quota: %v", err)
	}
	if err := l.Write("alice", "staff", "/data/a", 60, 0); !errors.Is(err, impl.ErrBlockHardLimit) {
		t.Fatalf("group hard: want ErrBlockHardLimit, got %v", err)
	}
	if got := l.Usage("alice", "staff").Blocks; got != 0 {
		t.Fatalf("usage after reject = %d, want 0", got)
	}
}

func TestSoftGraceAllowsWithinWindow(t *testing.T) {
	l := impl.NewQuotaLedger(100)
	quotaUser(t, l, "alice", impl.QuotaSpec{BlockSoft: 50})
	if err := l.Write("alice", "staff", "/data/a", 60, 0); err != nil {
		t.Fatalf("cross soft: %v", err)
	}
	if err := l.Write("alice", "staff", "/data/a", 10, 50); err != nil {
		t.Fatalf("within grace: %v", err)
	}
	if got := l.Usage("alice", "staff").Blocks; got != 70 {
		t.Fatalf("usage = %d, want 70", got)
	}
}

func TestSoftGraceRejectsAfterExpiry(t *testing.T) {
	l := impl.NewQuotaLedger(100)
	quotaUser(t, l, "alice", impl.QuotaSpec{BlockSoft: 50})
	if err := l.Write("alice", "staff", "/data/a", 60, 0); err != nil {
		t.Fatalf("cross soft: %v", err)
	}
	if err := l.Write("alice", "staff", "/data/a", 10, 101); !errors.Is(err, impl.ErrBlockGraceExpired) {
		t.Fatalf("expired: want ErrBlockGraceExpired, got %v", err)
	}
	if got := l.Usage("alice", "staff").Blocks; got != 60 {
		t.Fatalf("usage after reject = %d, want 60", got)
	}
}

func TestRemoveFreesUsage(t *testing.T) {
	l := impl.NewQuotaLedger(100)
	if err := l.Write("alice", "staff", "/data/a", 10, 0); err != nil {
		t.Fatalf("write a: %v", err)
	}
	if err := l.Write("alice", "staff", "/data/b", 20, 1); err != nil {
		t.Fatalf("write b: %v", err)
	}
	if err := l.Remove("alice", "staff", "/data/a"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	u := l.Usage("alice", "staff")
	if u.Blocks != 20 || u.Files != 1 {
		t.Fatalf("usage = %+v, want blocks 20 files 1", u)
	}
	if _, ok := l.FileSize("alice", "staff", "/data/a"); ok {
		t.Fatal("removed file still present")
	}
	if err := l.Remove("alice", "staff", "/data/a"); !errors.Is(err, impl.ErrNoSuchFile) {
		t.Fatalf("remove missing: want ErrNoSuchFile, got %v", err)
	}
}

func TestUsageSeparatedPerPair(t *testing.T) {
	l := impl.NewQuotaLedger(100)
	if err := l.Write("alice", "staff", "/data/a", 10, 0); err != nil {
		t.Fatalf("write staff: %v", err)
	}
	if err := l.Write("alice", "games", "/data/b", 20, 1); err != nil {
		t.Fatalf("write games: %v", err)
	}
	if got := l.Usage("alice", "staff").Blocks; got != 10 {
		t.Fatalf("staff blocks = %d, want 10", got)
	}
	if got := l.Usage("alice", "games").Blocks; got != 20 {
		t.Fatalf("games blocks = %d, want 20", got)
	}
	st := l.Stats()
	if st.Files != 2 || st.Blocks != 30 {
		t.Fatalf("stats = %+v", st)
	}
}

func TestFilesSorted(t *testing.T) {
	l := impl.NewQuotaLedger(100)
	if err := l.Write("alice", "staff", "/data/z", 1, 0); err != nil {
		t.Fatalf("write z: %v", err)
	}
	if err := l.Write("alice", "staff", "/data/a", 1, 1); err != nil {
		t.Fatalf("write a: %v", err)
	}
	files := l.Files("alice", "staff")
	if len(files) != 2 || files[0] != "/data/a" || files[1] != "/data/z" {
		t.Fatalf("files = %v", files)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	l := impl.NewQuotaLedger(100)
	quotaUser(t, l, "alice", impl.QuotaSpec{BlockSoft: 50, InodeHard: 5})
	if err := l.SetGroupQuota("staff", impl.QuotaSpec{BlockHard: 500}); err != nil {
		t.Fatalf("set group quota: %v", err)
	}
	if err := l.Write("alice", "staff", "/data/a", 60, 0); err != nil {
		t.Fatalf("write: %v", err)
	}
	snap := l.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	restored := impl.NewQuotaLedger(1)
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	u := restored.Usage("alice", "staff")
	if u.Blocks != 60 || u.Files != 1 {
		t.Fatalf("restored usage = %+v, want blocks 60 files 1", u)
	}
	if spec, ok := restored.UserQuota("alice"); !ok || spec.BlockSoft != 50 {
		t.Fatalf("restored user quota = %+v ok=%v", spec, ok)
	}
	if err := restored.Write("alice", "staff", "/data/a", 10, 50); err != nil {
		t.Fatalf("write within restored grace: %v", err)
	}
	if err := restored.Write("alice", "staff", "/data/a", 10, 200); !errors.Is(err, impl.ErrBlockGraceExpired) {
		t.Fatalf("expired after restore: want ErrBlockGraceExpired, got %v", err)
	}
}

func TestRestoreRejectsBadVersion(t *testing.T) {
	l := impl.NewQuotaLedger(100)
	if err := l.Restore(impl.QuotaSnapshot{Version: 0}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("version 0: want ErrInvalidInput, got %v", err)
	}
	if err := l.Restore(impl.QuotaSnapshot{Version: 9}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("version 9: want ErrInvalidInput, got %v", err)
	}
	if got := l.Usage("alice", "staff").Blocks; got != 0 {
		t.Fatalf("usage after failed restore = %d, want 0", got)
	}
}
