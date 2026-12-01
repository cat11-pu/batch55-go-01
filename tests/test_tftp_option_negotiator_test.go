package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-net-12"
)

var startTime = time.Date(2026, 4, 8, 10, 0, 0, 0, time.UTC)

func newSession(total int) *impl.TftpSession {
	return impl.NewTftpSession(impl.TftpConfig{
		BlockSize:   512,
		Timeout:     time.Second,
		MaxRetries:  2,
		TotalBlocks: total,
	})
}

func startTransfer(t *testing.T, s *impl.TftpSession) {
	t.Helper()
	if _, err := s.Request("firmware.bin", nil); err != nil {
		t.Fatalf("request: %v", err)
	}
	if err := s.ApplyOACK(nil); err != nil {
		t.Fatalf("apply oack: %v", err)
	}
}

func TestRequestBuildsOffer(t *testing.T) {
	s := newSession(4)
	plan, err := s.Request("firmware.bin", map[string]string{"blksize": "1024", "timeout": "5"})
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if plan.Filename != "firmware.bin" || plan.Mode != "octet" {
		t.Fatalf("plan = %+v", plan)
	}
	if plan.BlockSize != 1024 {
		t.Fatalf("block size = %d, want 1024", plan.BlockSize)
	}
	if plan.Timeout != 5*time.Second {
		t.Fatalf("timeout = %s, want 5s", plan.Timeout)
	}
	if len(plan.Options) != 2 || plan.Options["blksize"] != "1024" || plan.Options["timeout"] != "5" {
		t.Fatalf("options = %v", plan.Options)
	}
	if plan.Fallback {
		t.Fatal("valid options must not fall back")
	}
}

func TestRequestDefaults(t *testing.T) {
	s := newSession(4)
	plan, err := s.Request("firmware.bin", nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if plan.BlockSize != 512 {
		t.Fatalf("block size = %d, want 512", plan.BlockSize)
	}
	if plan.Timeout != time.Second {
		t.Fatalf("timeout = %s, want 1s", plan.Timeout)
	}
	if len(plan.Options) != 0 {
		t.Fatalf("options = %v, want empty", plan.Options)
	}
}

func TestRequestRejectsEmptyFilename(t *testing.T) {
	s := newSession(4)
	if _, err := s.Request("", nil); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestRequestFallsBackOnBadBlockSize(t *testing.T) {
	s := newSession(4)
	plan, err := s.Request("firmware.bin", map[string]string{"blksize": "70000"})
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if !plan.Fallback {
		t.Fatal("out-of-range block size should fall back")
	}
	if plan.BlockSize != 512 {
		t.Fatalf("block size = %d, want 512", plan.BlockSize)
	}
	if plan.Timeout != time.Second {
		t.Fatalf("timeout = %s, want 1s", plan.Timeout)
	}
	if len(plan.Options) != 0 {
		t.Fatalf("options = %v, want empty after fallback", plan.Options)
	}
}

func TestApplyOACKLocksParams(t *testing.T) {
	s := newSession(4)
	if _, err := s.Request("firmware.bin", map[string]string{"blksize": "1024"}); err != nil {
		t.Fatalf("request: %v", err)
	}
	if err := s.ApplyOACK(map[string]string{"blksize": "1024"}); err != nil {
		t.Fatalf("apply oack: %v", err)
	}
	if got := s.Plan().BlockSize; got != 1024 {
		t.Fatalf("block size = %d, want 1024", got)
	}
	if got := s.Phase(); got != "transferring" {
		t.Fatalf("phase = %q, want transferring", got)
	}
	if err := s.ApplyOACK(map[string]string{"blksize": "1024"}); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("second apply: want ErrInvalidState, got %v", err)
	}
}

func TestApplyOACKMismatch(t *testing.T) {
	s := newSession(4)
	if _, err := s.Request("firmware.bin", map[string]string{"blksize": "1024"}); err != nil {
		t.Fatalf("request: %v", err)
	}
	if err := s.ApplyOACK(map[string]string{"blksize": "8192"}); !errors.Is(err, impl.ErrOptionMismatch) {
		t.Fatalf("want ErrOptionMismatch, got %v", err)
	}
	if got := s.Phase(); got != "requested" {
		t.Fatalf("phase = %q, want requested", got)
	}
}

func TestApplyOACKUnexpectedOption(t *testing.T) {
	s := newSession(4)
	if _, err := s.Request("firmware.bin", nil); err != nil {
		t.Fatalf("request: %v", err)
	}
	if err := s.ApplyOACK(map[string]string{"windowing": "4"}); !errors.Is(err, impl.ErrOptionUnexpected) {
		t.Fatalf("want ErrOptionUnexpected, got %v", err)
	}
	if got := s.Phase(); got != "requested" {
		t.Fatalf("phase = %q, want requested", got)
	}
}

func TestNextBlockSequentialAndOutstanding(t *testing.T) {
	s := newSession(4)
	startTransfer(t, s)
	block, err := s.NextBlock()
	if err != nil {
		t.Fatalf("next block: %v", err)
	}
	if block.Seq != 1 || block.Number != 1 || block.Offset != 0 || block.Size != 512 || block.Last {
		t.Fatalf("block = %+v", block)
	}
	if _, err := s.NextBlock(); !errors.Is(err, impl.ErrBlockOutstanding) {
		t.Fatalf("want ErrBlockOutstanding, got %v", err)
	}
	if _, err := s.OnAck(1, startTime); err != nil {
		t.Fatalf("ack: %v", err)
	}
	second, err := s.NextBlock()
	if err != nil {
		t.Fatalf("second block: %v", err)
	}
	if second.Seq != 2 || second.Number != 2 || second.Offset != 512 {
		t.Fatalf("second block = %+v", second)
	}
}

func TestNextBlockRequiresOACK(t *testing.T) {
	s := newSession(4)
	if _, err := s.Request("firmware.bin", nil); err != nil {
		t.Fatalf("request: %v", err)
	}
	if _, err := s.NextBlock(); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("want ErrInvalidState, got %v", err)
	}
}

func TestOnAckAdvances(t *testing.T) {
	s := newSession(5)
	startTransfer(t, s)
	if _, err := s.NextBlock(); err != nil {
		t.Fatalf("next block: %v", err)
	}
	progress, err := s.OnAck(1, startTime)
	if err != nil {
		t.Fatalf("ack: %v", err)
	}
	if progress.Seq != 1 || progress.Acked != 1 || progress.Remaining != 4 || progress.Done {
		t.Fatalf("progress = %+v", progress)
	}
	if got := s.Stats().Acked; got != 1 {
		t.Fatalf("acked = %d, want 1", got)
	}
}

func TestOnAckUnexpectedBlock(t *testing.T) {
	s := newSession(5)
	startTransfer(t, s)
	if _, err := s.NextBlock(); err != nil {
		t.Fatalf("next block: %v", err)
	}
	if _, err := s.OnAck(2, startTime); !errors.Is(err, impl.ErrUnexpectedAck) {
		t.Fatalf("want ErrUnexpectedAck, got %v", err)
	}
	if got := s.Stats().Duplicates; got != 1 {
		t.Fatalf("duplicates = %d, want 1", got)
	}
	if _, err := s.OnAck(1, startTime); err != nil {
		t.Fatalf("retry with right block: %v", err)
	}
}

func TestOnTimeoutRetransmits(t *testing.T) {
	s := newSession(5)
	startTransfer(t, s)
	if _, err := s.NextBlock(); err != nil {
		t.Fatalf("next block: %v", err)
	}
	rt, err := s.OnTimeout(startTime.Add(time.Second))
	if err != nil {
		t.Fatalf("timeout: %v", err)
	}
	if rt.Seq != 1 || rt.Number != 1 || rt.Attempts != 1 {
		t.Fatalf("retransmit = %+v", rt)
	}
	if got := s.Stats().Retransmits; got != 1 {
		t.Fatalf("retransmits = %d, want 1", got)
	}
	if _, err := s.NextBlock(); !errors.Is(err, impl.ErrBlockOutstanding) {
		t.Fatalf("want ErrBlockOutstanding, got %v", err)
	}
}

func TestCompleteTransfer(t *testing.T) {
	s := newSession(3)
	startTransfer(t, s)
	var last impl.Progress
	for i := 1; i <= 3; i++ {
		block, err := s.NextBlock()
		if err != nil {
			t.Fatalf("block %d: %v", i, err)
		}
		if block.Seq != uint32(i) {
			t.Fatalf("seq = %d, want %d", block.Seq, i)
		}
		if block.Last != (i == 3) {
			t.Fatalf("block %d last = %v", i, block.Last)
		}
		last, err = s.OnAck(uint16(i), startTime)
		if err != nil {
			t.Fatalf("ack %d: %v", i, err)
		}
	}
	if !last.Done || last.Acked != 3 || last.Remaining != 0 {
		t.Fatalf("final progress = %+v", last)
	}
	if got := s.Phase(); got != "done" {
		t.Fatalf("phase = %q, want done", got)
	}
	if _, err := s.NextBlock(); !errors.Is(err, impl.ErrTransferDone) {
		t.Fatalf("want ErrTransferDone, got %v", err)
	}
}

func TestSnapshotRestoreMidTransfer(t *testing.T) {
	s := newSession(4)
	startTransfer(t, s)
	if _, err := s.NextBlock(); err != nil {
		t.Fatalf("first block: %v", err)
	}
	if _, err := s.OnAck(1, startTime); err != nil {
		t.Fatalf("first ack: %v", err)
	}
	if _, err := s.NextBlock(); err != nil {
		t.Fatalf("second block: %v", err)
	}
	snap, err := s.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := newSession(4)
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.Phase(); got != "transferring" {
		t.Fatalf("phase = %q, want transferring", got)
	}
	if _, err := restored.NextBlock(); !errors.Is(err, impl.ErrBlockOutstanding) {
		t.Fatalf("want ErrBlockOutstanding, got %v", err)
	}
	if _, err := restored.OnAck(2, startTime); err != nil {
		t.Fatalf("ack after restore: %v", err)
	}
	third, err := restored.NextBlock()
	if err != nil {
		t.Fatalf("third block: %v", err)
	}
	if third.Seq != 3 || third.Number != 3 || third.Offset != 1024 {
		t.Fatalf("third block = %+v", third)
	}
}

func TestRestoreRejectsUnknownVersion(t *testing.T) {
	s := newSession(4)
	if err := s.Restore(impl.TftpState{Version: 7}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}
