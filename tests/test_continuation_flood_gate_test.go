package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-net-06"
)

func newBudget(t *testing.T, maxFrames, maxBytes, connFrames int) *impl.ContinuationBudget {
	t.Helper()
	b, err := impl.NewContinuationBudget(impl.ContinuationConfig{
		MaxHeaderFrames:  maxFrames,
		MaxHeaderBytes:   maxBytes,
		ConnectionFrames: connFrames,
		WindowMS:         1000,
		Now:              func() time.Time { return time.Unix(0, 0) },
	})
	if err != nil {
		t.Fatalf("new budget: %v", err)
	}
	return b
}

func TestNewRejectsInvalidConfig(t *testing.T) {
	_, err := impl.NewContinuationBudget(impl.ContinuationConfig{
		MaxHeaderFrames:  0,
		MaxHeaderBytes:   1024,
		ConnectionFrames: 64,
		WindowMS:         1000,
	})
	if !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("want ErrInvalidConfig, got %v", err)
	}
}

func TestBeginRejectsZeroStream(t *testing.T) {
	b := newBudget(t, 8, 1024, 64)
	err := b.BeginHeaders(0, impl.HeaderFragment{EndHeaders: true, PayloadBytes: 10, FieldCount: 1})
	if !errors.Is(err, impl.ErrInvalidStreamID) {
		t.Fatalf("want ErrInvalidStreamID, got %v", err)
	}
}

func TestBeginRejectsNegativePayload(t *testing.T) {
	b := newBudget(t, 8, 1024, 64)
	err := b.BeginHeaders(1, impl.HeaderFragment{PayloadBytes: -1, FieldCount: 1})
	if !errors.Is(err, impl.ErrInvalidFragment) {
		t.Fatalf("want ErrInvalidFragment, got %v", err)
	}
}

func TestCompletedBlockIsRoutable(t *testing.T) {
	b := newBudget(t, 8, 1024, 64)
	err := b.BeginHeaders(1, impl.HeaderFragment{EndHeaders: true, PayloadBytes: 100, FieldCount: 3})
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if !b.RoutingReady(1) {
		t.Fatal("stream 1 should be routable")
	}
	if n := b.PendingStreams(); n != 0 {
		t.Fatalf("pending = %d, want 0", n)
	}
	stats := b.Stats()
	if stats.BlocksBegun != 1 || stats.BlocksCompleted != 1 || stats.Bytes != 100 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestDuplicateHeaderBlockRejected(t *testing.T) {
	b := newBudget(t, 8, 1024, 64)
	if err := b.BeginHeaders(1, impl.HeaderFragment{PayloadBytes: 10, FieldCount: 1}); err != nil {
		t.Fatalf("begin: %v", err)
	}
	err := b.BeginHeaders(1, impl.HeaderFragment{PayloadBytes: 10, FieldCount: 1})
	if !errors.Is(err, impl.ErrDuplicateHeaderBlock) {
		t.Fatalf("want ErrDuplicateHeaderBlock, got %v", err)
	}
}

func TestContinuationWithoutPendingBlock(t *testing.T) {
	b := newBudget(t, 8, 1024, 64)
	err := b.AppendContinuation(7, impl.HeaderFragment{PayloadBytes: 10, FieldCount: 1})
	if !errors.Is(err, impl.ErrNoPendingHeaderBlock) {
		t.Fatalf("want ErrNoPendingHeaderBlock, got %v", err)
	}
}

func TestHeaderFrameLimit(t *testing.T) {
	b := newBudget(t, 4, 4096, 64)
	if err := b.BeginHeaders(1, impl.HeaderFragment{PayloadBytes: 10, FieldCount: 1}); err != nil {
		t.Fatalf("begin: %v", err)
	}
	for i := 0; i < 3; i++ {
		if err := b.AppendContinuation(1, impl.HeaderFragment{PayloadBytes: 10, FieldCount: 1}); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}
	err := b.AppendContinuation(1, impl.HeaderFragment{PayloadBytes: 10, FieldCount: 1})
	if !errors.Is(err, impl.ErrHeaderFlood) {
		t.Fatalf("want ErrHeaderFlood, got %v", err)
	}
}

func TestHeaderByteLimit(t *testing.T) {
	b := newBudget(t, 8, 1000, 64)
	if err := b.BeginHeaders(1, impl.HeaderFragment{PayloadBytes: 400, FieldCount: 1}); err != nil {
		t.Fatalf("begin: %v", err)
	}
	err := b.AppendContinuation(1, impl.HeaderFragment{PayloadBytes: 700, FieldCount: 1})
	if !errors.Is(err, impl.ErrHeaderBytesExceeded) {
		t.Fatalf("want ErrHeaderBytesExceeded, got %v", err)
	}
}

func TestConnectionFrameBudget(t *testing.T) {
	b := newBudget(t, 16, 4096, 8)
	if err := b.BeginHeaders(1, impl.HeaderFragment{PayloadBytes: 10, FieldCount: 1}); err != nil {
		t.Fatalf("begin: %v", err)
	}
	for i := 0; i < 7; i++ {
		if err := b.AppendContinuation(1, impl.HeaderFragment{PayloadBytes: 10, FieldCount: 1}); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}
	err := b.AppendContinuation(1, impl.HeaderFragment{PayloadBytes: 10, FieldCount: 1})
	if !errors.Is(err, impl.ErrConnectionBudget) {
		t.Fatalf("want ErrConnectionBudget, got %v", err)
	}
}

func TestAbortRemovesPendingBlock(t *testing.T) {
	b := newBudget(t, 8, 1024, 64)
	if err := b.BeginHeaders(1, impl.HeaderFragment{PayloadBytes: 10, FieldCount: 1}); err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := b.AbortStream(1); err != nil {
		t.Fatalf("abort: %v", err)
	}
	if n := b.PendingStreams(); n != 0 {
		t.Fatalf("pending = %d, want 0", n)
	}
	err := b.AppendContinuation(1, impl.HeaderFragment{PayloadBytes: 10, FieldCount: 1})
	if !errors.Is(err, impl.ErrNoPendingHeaderBlock) {
		t.Fatalf("want ErrNoPendingHeaderBlock, got %v", err)
	}
}

func TestAbortUnknownStreamRejected(t *testing.T) {
	b := newBudget(t, 8, 1024, 64)
	if err := b.AbortStream(99); !errors.Is(err, impl.ErrNoPendingHeaderBlock) {
		t.Fatalf("want ErrNoPendingHeaderBlock, got %v", err)
	}
}

func TestStatsCounters(t *testing.T) {
	b := newBudget(t, 8, 1024, 64)
	if err := b.BeginHeaders(1, impl.HeaderFragment{PayloadBytes: 100, FieldCount: 2}); err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := b.AppendContinuation(1, impl.HeaderFragment{EndHeaders: true, PayloadBytes: 50, FieldCount: 1}); err != nil {
		t.Fatalf("append: %v", err)
	}
	stats := b.Stats()
	if stats.BlocksBegun != 1 || stats.BlocksCompleted != 1 {
		t.Fatalf("block counts = %+v", stats)
	}
	if stats.Fragments != 2 || stats.Bytes != 150 {
		t.Fatalf("frame counts = %+v", stats)
	}
	if !b.RoutingReady(1) {
		t.Fatal("stream 1 should be routable after END_HEADERS")
	}
}

func TestSnapshotRestorePendingBlock(t *testing.T) {
	b := newBudget(t, 8, 1024, 64)
	if err := b.BeginHeaders(1, impl.HeaderFragment{PayloadBytes: 100, FieldCount: 2}); err != nil {
		t.Fatalf("begin: %v", err)
	}
	state, err := b.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if state.Version != 1 {
		t.Fatalf("version = %d, want 1", state.Version)
	}
	restored := newBudget(t, 8, 1024, 64)
	if err := restored.Restore(state); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if n := restored.PendingStreams(); n != 1 {
		t.Fatalf("restored pending = %d, want 1", n)
	}
	if err := restored.AppendContinuation(1, impl.HeaderFragment{EndHeaders: true, PayloadBytes: 50, FieldCount: 1}); err != nil {
		t.Fatalf("append restored: %v", err)
	}
	if !restored.RoutingReady(1) {
		t.Fatal("restored stream should be routable")
	}
}

func TestRestoreRejectsUnknownVersion(t *testing.T) {
	b := newBudget(t, 8, 1024, 64)
	if err := b.BeginHeaders(1, impl.HeaderFragment{PayloadBytes: 10, FieldCount: 1}); err != nil {
		t.Fatalf("begin: %v", err)
	}
	state, err := b.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	state.Version = 9
	if err := b.Restore(state); !errors.Is(err, impl.ErrSnapshotVersion) {
		t.Fatalf("want ErrSnapshotVersion, got %v", err)
	}
	if n := b.PendingStreams(); n != 1 {
		t.Fatalf("pending after failed restore = %d, want 1", n)
	}
}

func TestResetClearsState(t *testing.T) {
	b := newBudget(t, 8, 1024, 64)
	if err := b.BeginHeaders(1, impl.HeaderFragment{EndHeaders: true, PayloadBytes: 10, FieldCount: 1}); err != nil {
		t.Fatalf("begin: %v", err)
	}
	b.Reset()
	if n := b.PendingStreams(); n != 0 {
		t.Fatalf("pending after reset = %d, want 0", n)
	}
	if b.RoutingReady(1) {
		t.Fatal("stream still routable after reset")
	}
	if stats := b.Stats(); stats != (impl.ContinuationStats{}) {
		t.Fatalf("stats after reset = %+v", stats)
	}
	if n := b.ConnectionFramesRemaining(); n != 64 {
		t.Fatalf("frames after reset = %d, want 64", n)
	}
}
