package task

import (
	"bytes"
	"errors"
	"testing"

	impl "gsb/batch55-go-av-08"
)

func newRollup(t *testing.T, maxServices, maxPending int) *impl.CaptionRollup {
	t.Helper()
	c, err := impl.NewCaptionRollup(impl.RollupConfig{MaxServices: maxServices, MaxPendingBytes: maxPending})
	if err != nil {
		t.Fatalf("new rollup: %v", err)
	}
	return c
}

func feedPacket(t *testing.T, c *impl.CaptionRollup, header, body byte) {
	t.Helper()
	if err := c.Feed(0xFF, header, body); err != nil {
		t.Fatalf("feed packet %02X: %v", header, err)
	}
}

func TestNewRejectsInvalidConfig(t *testing.T) {
	for _, cfg := range []impl.RollupConfig{
		{MaxServices: 0, MaxPendingBytes: 64},
		{MaxServices: 8, MaxPendingBytes: 64},
		{MaxServices: 4, MaxPendingBytes: 0},
	} {
		if _, err := impl.NewCaptionRollup(cfg); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("cfg %+v: want ErrInvalidConfig, got %v", cfg, err)
		}
	}
	newRollup(t, 4, 64)
}

func TestFeedRejectsNonDTVCCTriplet(t *testing.T) {
	c := newRollup(t, 4, 64)
	if err := c.Feed(0x7F, 0x01, 0x20); !errors.Is(err, impl.ErrInvalidTriplet) {
		t.Fatalf("invalid bit: want ErrInvalidTriplet, got %v", err)
	}
	if err := c.Feed(0x81, 0x01, 0x20); !errors.Is(err, impl.ErrInvalidTriplet) {
		t.Fatalf("wrong type: want ErrInvalidTriplet, got %v", err)
	}
	if got := c.Stats().Triplets; got != 0 {
		t.Fatalf("rejected triplets must not be counted, got %d", got)
	}
}

func TestSingleBytePacketCountsAndPayload(t *testing.T) {
	c := newRollup(t, 4, 64)
	feedPacket(t, c, 0x01, 0x20)
	if got := c.Packets(); got != 1 {
		t.Fatalf("want 1 packet, got %d", got)
	}
	if got := c.PayloadBytes(); got != 1 {
		t.Fatalf("want 1 payload byte, got %d", got)
	}
	if got := c.PendingBytes(); got != 0 {
		t.Fatalf("want 0 pending bytes, got %d", got)
	}
	blocks := c.Blocks(1)
	if len(blocks) != 1 {
		t.Fatalf("want 1 service block, got %d", len(blocks))
	}
	if len(blocks[0]) != 0 {
		t.Fatalf("want empty block payload, got %v", blocks[0])
	}
}

func TestSequenceGapIncrementsBreaks(t *testing.T) {
	c := newRollup(t, 4, 64)
	for _, header := range []byte{0x01, 0x41, 0x81, 0x01} {
		feedPacket(t, c, header, 0x20)
	}
	if got := c.Packets(); got != 4 {
		t.Fatalf("want 4 packets, got %d", got)
	}
	if got := c.SequenceBreaks(); got != 1 {
		t.Fatalf("want 1 sequence break, got %d", got)
	}
}

func TestFeedRejectsContinuationWithoutPacket(t *testing.T) {
	c := newRollup(t, 4, 64)
	if err := c.Feed(0xFE, 0x41, 0x42); !errors.Is(err, impl.ErrUnexpectedData) {
		t.Fatalf("want ErrUnexpectedData, got %v", err)
	}
}

func TestFeedServiceStoresBlockPayload(t *testing.T) {
	c := newRollup(t, 4, 64)
	if err := c.FeedService(1, []byte{0x41, 0x42}); err != nil {
		t.Fatalf("first block: %v", err)
	}
	if err := c.FeedService(1, []byte{0x43, 0x44}); err != nil {
		t.Fatalf("second block: %v", err)
	}
	blocks := c.Blocks(1)
	if len(blocks) != 2 {
		t.Fatalf("want 2 blocks, got %d", len(blocks))
	}
	if !bytes.Equal(blocks[0], []byte{0x41, 0x42}) {
		t.Fatalf("block 0: got %v", blocks[0])
	}
	if !bytes.Equal(blocks[1], []byte{0x43, 0x44}) {
		t.Fatalf("block 1: got %v", blocks[1])
	}
	if got := c.Stats().Blocks; got != 2 {
		t.Fatalf("want 2 blocks counted, got %d", got)
	}
}

func TestFeedServiceRejectsUnknownService(t *testing.T) {
	c := newRollup(t, 2, 64)
	if err := c.FeedService(3, []byte{0x41}); !errors.Is(err, impl.ErrUnknownService) {
		t.Fatalf("want ErrUnknownService, got %v", err)
	}
	if err := c.FeedService(0, []byte{0x41}); !errors.Is(err, impl.ErrUnknownService) {
		t.Fatalf("service 0: want ErrUnknownService, got %v", err)
	}
	if err := c.FeedService(2, []byte{0x41}); err != nil {
		t.Fatalf("service 2: %v", err)
	}
}

func TestDefineWindowRowsAndLines(t *testing.T) {
	c := newRollup(t, 4, 64)
	if err := c.FeedService(1, []byte{0x18, 0, 3, 8}); err != nil {
		t.Fatalf("define window: %v", err)
	}
	rows, err := c.WindowRows(0)
	if err != nil {
		t.Fatalf("window rows: %v", err)
	}
	if rows != 3 {
		t.Fatalf("want 3 rows, got %d", rows)
	}
	lines, err := c.WindowLines(0)
	if err != nil {
		t.Fatalf("window lines: %v", err)
	}
	if len(lines) != 3 {
		t.Fatalf("want 3 lines, got %d", len(lines))
	}
	for i, line := range lines {
		if line != "" {
			t.Fatalf("line %d: want empty, got %q", i, line)
		}
	}
}

func TestWindowWriteAtBottomRow(t *testing.T) {
	c := newRollup(t, 4, 64)
	if err := c.FeedService(1, []byte{0x18, 0, 3, 8}); err != nil {
		t.Fatalf("define window: %v", err)
	}
	if err := c.FeedService(1, []byte{'A', 'B'}); err != nil {
		t.Fatalf("write: %v", err)
	}
	lines, err := c.WindowLines(0)
	if err != nil {
		t.Fatalf("window lines: %v", err)
	}
	if len(lines) != 3 || lines[0] != "" || lines[1] != "" || lines[2] != "AB" {
		t.Fatalf("unexpected lines: %v", lines)
	}
}

func TestRedefineWindowClearsLines(t *testing.T) {
	c := newRollup(t, 4, 64)
	if err := c.FeedService(1, []byte{0x18, 0, 3, 8}); err != nil {
		t.Fatalf("define window: %v", err)
	}
	if err := c.FeedService(1, []byte{'A', 'B'}); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := c.FeedService(1, []byte{0x18, 0, 2, 4}); err != nil {
		t.Fatalf("redefine window: %v", err)
	}
	rows, err := c.WindowRows(0)
	if err != nil {
		t.Fatalf("window rows: %v", err)
	}
	if rows != 2 {
		t.Fatalf("want 2 rows after redefine, got %d", rows)
	}
	lines, err := c.WindowLines(0)
	if err != nil {
		t.Fatalf("window lines: %v", err)
	}
	if len(lines) != 2 || lines[0] != "" || lines[1] != "" {
		t.Fatalf("redefined window keeps text: %v", lines)
	}
}

func TestWindowAccessorErrors(t *testing.T) {
	c := newRollup(t, 4, 64)
	if _, err := c.WindowLines(0); !errors.Is(err, impl.ErrNoWindow) {
		t.Fatalf("lines before define: want ErrNoWindow, got %v", err)
	}
	if _, err := c.WindowRows(0); !errors.Is(err, impl.ErrNoWindow) {
		t.Fatalf("rows before define: want ErrNoWindow, got %v", err)
	}
	if err := c.FeedService(1, []byte{0x18, 0, 3, 8}); err != nil {
		t.Fatalf("define window: %v", err)
	}
	if _, err := c.WindowLines(5); !errors.Is(err, impl.ErrNoWindow) {
		t.Fatalf("unknown window lines: want ErrNoWindow, got %v", err)
	}
	if _, err := c.WindowRows(5); !errors.Is(err, impl.ErrNoWindow) {
		t.Fatalf("unknown window rows: want ErrNoWindow, got %v", err)
	}
}

func TestSetPenLocationInsideWindow(t *testing.T) {
	c := newRollup(t, 4, 64)
	if err := c.FeedService(1, []byte{0x18, 0, 3, 8}); err != nil {
		t.Fatalf("define window: %v", err)
	}
	if err := c.FeedService(1, []byte{0x19, 0, 1, 2}); err != nil {
		t.Fatalf("set pen: %v", err)
	}
	if err := c.FeedService(1, []byte{'X', 'Y'}); err != nil {
		t.Fatalf("write: %v", err)
	}
	lines, err := c.WindowLines(0)
	if err != nil {
		t.Fatalf("window lines: %v", err)
	}
	if len(lines) != 3 || lines[0] != "" || lines[1] != "  XY" || lines[2] != "" {
		t.Fatalf("unexpected lines: %v", lines)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	c := newRollup(t, 4, 64)
	feedPacket(t, c, 0x01, 0x40)
	if err := c.FeedService(1, []byte{0x18, 0, 3, 8}); err != nil {
		t.Fatalf("define window: %v", err)
	}
	if err := c.FeedService(1, []byte{'A', 'B'}); err != nil {
		t.Fatalf("write: %v", err)
	}
	snap := c.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("want snapshot version 1, got %d", snap.Version)
	}
	restored := newRollup(t, 4, 64)
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.Packets(); got != 1 {
		t.Fatalf("want 1 restored packet, got %d", got)
	}
	lines, err := restored.WindowLines(0)
	if err != nil {
		t.Fatalf("restored lines: %v", err)
	}
	if len(lines) != 3 || lines[2] != "AB" {
		t.Fatalf("unexpected restored lines: %v", lines)
	}
	if got := len(restored.Blocks(1)); got != 2 {
		t.Fatalf("want 2 restored blocks, got %d", got)
	}
	if err := restored.FeedService(1, []byte{'C'}); err != nil {
		t.Fatalf("write after restore: %v", err)
	}
	lines, err = restored.WindowLines(0)
	if err != nil {
		t.Fatalf("lines after restore: %v", err)
	}
	if lines[2] != "ABC" {
		t.Fatalf("want ABC, got %q", lines[2])
	}
}

func TestRestoreRejectsSnapshotMismatch(t *testing.T) {
	c := newRollup(t, 4, 64)
	if err := c.FeedService(1, []byte{0x41}); err != nil {
		t.Fatalf("block: %v", err)
	}
	snap := c.Snapshot()
	bad := snap
	bad.Version = 2
	if err := c.Restore(bad); !errors.Is(err, impl.ErrSnapshotMismatch) {
		t.Fatalf("version: want ErrSnapshotMismatch, got %v", err)
	}
	other := newRollup(t, 3, 64)
	if err := other.Restore(snap); !errors.Is(err, impl.ErrSnapshotMismatch) {
		t.Fatalf("config: want ErrSnapshotMismatch, got %v", err)
	}
}

func TestStatsAndReset(t *testing.T) {
	c := newRollup(t, 4, 64)
	feedPacket(t, c, 0x01, 0x40)
	feedPacket(t, c, 0x41, 0x40)
	if err := c.FeedService(1, []byte{0x18, 0, 3, 8}); err != nil {
		t.Fatalf("define window: %v", err)
	}
	if err := c.FeedService(1, []byte{'A'}); err != nil {
		t.Fatalf("write: %v", err)
	}
	stats := c.Stats()
	if stats.Triplets != 2 || stats.Packets != 2 || stats.PayloadBytes != 2 {
		t.Fatalf("unexpected packet stats: %+v", stats)
	}
	if stats.Blocks != 4 || stats.Commands < 2 {
		t.Fatalf("unexpected block stats: %+v", stats)
	}
	if err := c.Reset(); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if stats := c.Stats(); stats != (impl.CaptionStats{}) {
		t.Fatalf("want empty stats after reset, got %+v", stats)
	}
	if got := c.Packets(); got != 0 {
		t.Fatalf("want 0 packets after reset, got %d", got)
	}
	if got := len(c.Blocks(1)); got != 0 {
		t.Fatalf("want 0 blocks after reset, got %d", got)
	}
	if _, err := c.WindowLines(0); !errors.Is(err, impl.ErrNoWindow) {
		t.Fatalf("window must be gone after reset, got %v", err)
	}
	feedPacket(t, c, 0x01, 0x20)
	if got := c.Packets(); got != 1 {
		t.Fatalf("want 1 packet after reset feed, got %d", got)
	}
}
