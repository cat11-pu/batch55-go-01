package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-net-06"
)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Unix(0, 0)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func newBudgetWithClock(t *testing.T, maxFrames, maxBytes, connFrames, windowMS int, clock *fakeClock) *impl.ContinuationBudget {
	t.Helper()
	b, err := impl.NewContinuationBudget(impl.ContinuationConfig{
		MaxHeaderFrames:  maxFrames,
		MaxHeaderBytes:   maxBytes,
		ConnectionFrames: connFrames,
		WindowMS:         windowMS,
		Now:              clock.Now,
	})
	if err != nil {
		t.Fatalf("new budget: %v", err)
	}
	return b
}

// TestDispositionFrameFlood 记录帧数超限的处置：错误码与累计计数。
func TestDispositionFrameFlood(t *testing.T) {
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
	stats := b.Stats()
	if stats.Fragments != 4 || stats.Bytes != 40 || stats.ConnectionErrors != 1 || stats.BlocksCompleted != 0 {
		t.Fatalf("flood stats = %+v", stats)
	}
	if err := b.BeginHeaders(2, impl.HeaderFragment{EndHeaders: true, PayloadBytes: 1, FieldCount: 1}); !errors.Is(err, impl.ErrConnectionClosed) {
		t.Fatalf("post-flood begin want ErrConnectionClosed, got %v", err)
	}
	if err := b.AppendContinuation(1, impl.HeaderFragment{PayloadBytes: 1, FieldCount: 1}); !errors.Is(err, impl.ErrConnectionClosed) {
		t.Fatalf("post-flood append want ErrConnectionClosed, got %v", err)
	}
	if b.RoutingReady(1) {
		t.Fatal("flooded stream must not be routable")
	}
}

// TestDispositionBytesExceeded 记录字节超限的处置：错误码、累计计数与连接清空。
func TestDispositionBytesExceeded(t *testing.T) {
	b := newBudget(t, 8, 1000, 64)
	if err := b.BeginHeaders(1, impl.HeaderFragment{PayloadBytes: 400, FieldCount: 1}); err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := b.BeginHeaders(3, impl.HeaderFragment{PayloadBytes: 100, FieldCount: 2}); err != nil {
		t.Fatalf("begin second: %v", err)
	}
	err := b.AppendContinuation(1, impl.HeaderFragment{PayloadBytes: 700, FieldCount: 1})
	if !errors.Is(err, impl.ErrHeaderBytesExceeded) {
		t.Fatalf("want ErrHeaderBytesExceeded, got %v", err)
	}
	stats := b.Stats()
	if stats.Fragments != 2 || stats.Bytes != 500 || stats.ConnectionErrors != 1 || stats.BlocksCompleted != 0 {
		t.Fatalf("byte stats = %+v", stats)
	}
	if n := b.PendingStreams(); n != 0 {
		t.Fatalf("pending after byte flood = %d, want 0", n)
	}
	if err := b.BeginHeaders(2, impl.HeaderFragment{EndHeaders: true, PayloadBytes: 1, FieldCount: 1}); !errors.Is(err, impl.ErrConnectionClosed) {
		t.Fatalf("post-byte-flood want ErrConnectionClosed, got %v", err)
	}
	if b.RoutingReady(1) || b.RoutingReady(3) {
		t.Fatal("routing set must stay empty after connection termination")
	}
}

// TestDispositionConnectionBudget 记录连接额度耗尽的处置与时间窗恢复。
func TestDispositionConnectionBudget(t *testing.T) {
	clock := newFakeClock()
	b := newBudgetWithClock(t, 16, 4096, 8, 1000, clock)
	if err := b.BeginHeaders(1, impl.HeaderFragment{PayloadBytes: 10, FieldCount: 1}); err != nil {
		t.Fatalf("begin: %v", err)
	}
	for i := 0; i < 7; i++ {
		if err := b.AppendContinuation(1, impl.HeaderFragment{PayloadBytes: 10, FieldCount: 1}); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}
	if n := b.ConnectionFramesRemaining(); n != 0 {
		t.Fatalf("remaining = %d, want 0", n)
	}
	err := b.AppendContinuation(1, impl.HeaderFragment{PayloadBytes: 10, FieldCount: 1})
	if !errors.Is(err, impl.ErrConnectionBudget) {
		t.Fatalf("want ErrConnectionBudget, got %v", err)
	}
	stats := b.Stats()
	if stats.Fragments != 8 || stats.Bytes != 80 || stats.ConnectionErrors != 0 || stats.RefilledWindows != 0 {
		t.Fatalf("budget stats = %+v", stats)
	}
	clock.Advance(999 * time.Millisecond)
	if err := b.AppendContinuation(1, impl.HeaderFragment{PayloadBytes: 10, FieldCount: 1}); !errors.Is(err, impl.ErrConnectionBudget) {
		t.Fatalf("same-window append want ErrConnectionBudget, got %v", err)
	}
	clock.Advance(2 * time.Millisecond)
	if err := b.AppendContinuation(1, impl.HeaderFragment{EndHeaders: true, PayloadBytes: 10, FieldCount: 1}); err != nil {
		t.Fatalf("refilled-window append: %v", err)
	}
	if n := b.ConnectionFramesRemaining(); n != 7 {
		t.Fatalf("refilled remaining = %d, want 7", n)
	}
	stats = b.Stats()
	if stats.RefilledWindows != 1 || stats.Fragments != 9 || stats.BlocksCompleted != 1 {
		t.Fatalf("refill stats = %+v", stats)
	}
	if !b.RoutingReady(1) {
		t.Fatal("stream 1 should be routable after END_HEADERS in new window")
	}
}

// TestDispositionPaddedBlock 验证带填充头块的解压前字节账：填充计字节、不计字段。
func TestDispositionPaddedBlock(t *testing.T) {
	b := newBudget(t, 8, 1000, 64)
	if err := b.BeginHeaders(1, impl.HeaderFragment{
		PayloadBytes: 100, PaddingBytes: 25, FieldCount: 2,
	}); err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := b.AppendContinuation(1, impl.HeaderFragment{
		EndHeaders: true, PayloadBytes: 50, PaddingBytes: 10, FieldCount: 1,
	}); err != nil {
		t.Fatalf("append: %v", err)
	}
	stats := b.Stats()
	if stats.Bytes != 185 || stats.Fragments != 2 || stats.PaddedFragments != 2 || stats.BlocksCompleted != 1 {
		t.Fatalf("padded stats = %+v", stats)
	}
	state, err := b.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if len(state.Pending) != 0 || len(state.Routable) != 1 || state.Routable[0] != 1 {
		t.Fatalf("snapshot routing set = %+v, pending = %+v", state.Routable, state.Pending)
	}
}

// TestDispositionAbortKeepsConnectionDebt 验证 Abort 不退连接额度。
func TestDispositionAbortKeepsConnectionDebt(t *testing.T) {
	b := newBudget(t, 8, 1000, 4)
	if err := b.BeginHeaders(1, impl.HeaderFragment{PayloadBytes: 10, FieldCount: 1}); err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := b.AppendContinuation(1, impl.HeaderFragment{PayloadBytes: 10, FieldCount: 1}); err != nil {
		t.Fatalf("append: %v", err)
	}
	if err := b.AbortStream(1); err != nil {
		t.Fatalf("abort: %v", err)
	}
	if n := b.ConnectionFramesRemaining(); n != 2 {
		t.Fatalf("remaining after abort = %d, want 2 (no refund)", n)
	}
	if err := b.AbortStream(1); !errors.Is(err, impl.ErrNoPendingHeaderBlock) {
		t.Fatalf("re-abort want ErrNoPendingHeaderBlock, got %v", err)
	}
	if b.RoutingReady(1) {
		t.Fatal("aborted stream must never be routable")
	}
}

// TestDispositionConcurrentCharges 验证并发片段不会重复扣减连接额度。
func TestDispositionConcurrentCharges(t *testing.T) {
	b := newBudget(t, 256, 1<<20, 50)
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = b.BeginHeaders(1, impl.HeaderFragment{PayloadBytes: 1, FieldCount: 1})
		}()
	}
	wg.Wait()
	if n := b.ConnectionFramesRemaining(); n != 49 {
		t.Fatalf("remaining after concurrent begins = %d, want 49", n)
	}
	stats := b.Stats()
	if stats.Fragments != 1 || stats.BlocksBegun != 1 {
		t.Fatalf("concurrent stats = %+v, want exactly one accepted block", stats)
	}
}

// TestDispositionAllInvalidConfigs 逐一验证四个非正配置字段都被拒绝。
func TestDispositionAllInvalidConfigs(t *testing.T) {
	base := impl.ContinuationConfig{
		MaxHeaderFrames:  8,
		MaxHeaderBytes:   1024,
		ConnectionFrames: 64,
		WindowMS:         1000,
		Now:              func() time.Time { return time.Unix(0, 0) },
	}
	cases := []func(*impl.ContinuationConfig){
		func(c *impl.ContinuationConfig) { c.MaxHeaderFrames = 0 },
		func(c *impl.ContinuationConfig) { c.MaxHeaderBytes = -1 },
		func(c *impl.ContinuationConfig) { c.ConnectionFrames = 0 },
		func(c *impl.ContinuationConfig) { c.WindowMS = -5 },
	}
	for i, mutate := range cases {
		cfg := base
		mutate(&cfg)
		if _, err := impl.NewContinuationBudget(cfg); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("case %d: want ErrInvalidConfig, got %v", i, err)
		}
	}
}

// TestDispositionPaddingCountsTowardBlockBytes 验证填充把块级字节账顶到上限时终止连接。
func TestDispositionPaddingCountsTowardBlockBytes(t *testing.T) {
	b := newBudget(t, 8, 100, 64)
	if err := b.BeginHeaders(1, impl.HeaderFragment{
		PayloadBytes: 60, PaddingBytes: 30, FieldCount: 2,
	}); err != nil {
		t.Fatalf("begin: %v", err)
	}
	err := b.AppendContinuation(1, impl.HeaderFragment{
		PayloadBytes: 5, PaddingBytes: 6, FieldCount: 1,
	})
	if !errors.Is(err, impl.ErrHeaderBytesExceeded) {
		t.Fatalf("want ErrHeaderBytesExceeded (60+30+5+6=101 > 100), got %v", err)
	}
	stats := b.Stats()
	if stats.Bytes != 90 || stats.Fragments != 1 || stats.PaddedFragments != 1 || stats.ConnectionErrors != 1 {
		t.Fatalf("padding block stats = %+v", stats)
	}
	if b.RoutingReady(1) {
		t.Fatal("terminated block must not be routable")
	}
}
