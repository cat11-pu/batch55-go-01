package task

import (
	"encoding/binary"
	"errors"
	"strings"
	"testing"
	"time"

	impl "gsb/batch55-go-net-19"
)

func pipelineConfig() impl.PipelineConfig {
	return impl.PipelineConfig{
		MaxInflight: 4,
		QueueWait:   5 * time.Second,
		IdleTimeout: 30 * time.Second,
		MaxConns:    2,
	}
}

func appendQuestion(msg []byte, name string, qtype uint16) []byte {
	for _, label := range strings.Split(strings.TrimSuffix(name, "."), ".") {
		if label == "" {
			continue
		}
		msg = append(msg, byte(len(label)))
		msg = append(msg, label...)
	}
	msg = append(msg, 0)
	msg = append(msg, byte(qtype>>8), byte(qtype))
	msg = append(msg, 0, 1)
	return msg
}

func frameMsg(msg []byte) []byte {
	out := make([]byte, 2, len(msg)+2)
	binary.BigEndian.PutUint16(out, uint16(len(msg)))
	return append(out, msg...)
}

func responseFrame(id uint16, name string, qtype uint16, data []byte) []byte {
	msg := make([]byte, 12)
	binary.BigEndian.PutUint16(msg[0:2], id)
	binary.BigEndian.PutUint16(msg[2:4], 0x8180)
	binary.BigEndian.PutUint16(msg[4:6], 1)
	binary.BigEndian.PutUint16(msg[6:8], 1)
	msg = appendQuestion(msg, name, qtype)
	msg = append(msg, data...)
	return frameMsg(msg)
}

func acquire(t *testing.T, p *impl.TcpPipeline, server string) impl.ConnID {
	t.Helper()
	conn, err := p.Acquire(server)
	if err != nil {
		t.Fatalf("acquire %s: %v", server, err)
	}
	return conn
}

func sendQuery(t *testing.T, p *impl.TcpPipeline, conn impl.ConnID, id uint16, now time.Time) impl.QueryID {
	t.Helper()
	qid, err := p.Send(conn, impl.Query{ID: id, Name: "a.example.", QType: 1}, now)
	if err != nil {
		t.Fatalf("send query %#x: %v", id, err)
	}
	return qid
}

func TestAcquireReturnsStableConnPerServer(t *testing.T) {
	p := impl.NewTcpPipeline(pipelineConfig())
	first := acquire(t, p, "8.8.8.8:53")
	second := acquire(t, p, "8.8.8.8:53")
	if first != second {
		t.Fatalf("conn ids differ: %d vs %d", first, second)
	}
	if got := p.Inflight(first); got != 0 {
		t.Fatalf("fresh conn inflight = %d, want 0", got)
	}
	if got := p.Stats().Acquired; got != 1 {
		t.Fatalf("acquired = %d, want 1", got)
	}
}

func TestAcquireRejectsBeyondConnectionLimit(t *testing.T) {
	cfg := pipelineConfig()
	cfg.MaxConns = 1
	p := impl.NewTcpPipeline(cfg)
	_ = acquire(t, p, "1.1.1.1:53")
	if _, err := p.Acquire("2.2.2.2:53"); !errors.Is(err, impl.ErrTooManyConnections) {
		t.Fatalf("want ErrTooManyConnections, got %v", err)
	}
}

func TestSendQueuesLengthPrefixedFrame(t *testing.T) {
	p := impl.NewTcpPipeline(pipelineConfig())
	conn := acquire(t, p, "8.8.8.8:53")
	t0 := time.Unix(1700000000, 0)
	sendQuery(t, p, conn, 0x1234, t0)
	frame, err := p.NextFrame(conn)
	if err != nil {
		t.Fatalf("next frame: %v", err)
	}
	if len(frame) != 29 {
		t.Fatalf("frame length = %d, want 29", len(frame))
	}
	if got := binary.BigEndian.Uint16(frame[0:2]); int(got) != len(frame)-2 {
		t.Fatalf("length prefix = %d, want %d", got, len(frame)-2)
	}
	if got := binary.BigEndian.Uint16(frame[2:4]); got != 0x1234 {
		t.Fatalf("query id = %#x, want 0x1234", got)
	}
	if got := binary.BigEndian.Uint16(frame[6:8]); got != 1 {
		t.Fatalf("qdcount = %d, want 1", got)
	}
	if frame[14] != 1 || frame[15] != 'a' || frame[16] != 7 {
		t.Fatalf("qname labels malformed: % x", frame[14:17])
	}
	if string(frame[17:24]) != "example" {
		t.Fatalf("qname label = %q, want example", string(frame[17:24]))
	}
	if got := binary.BigEndian.Uint16(frame[25:27]); got != 1 {
		t.Fatalf("qtype = %d, want 1", got)
	}
	if _, err := p.NextFrame(conn); !errors.Is(err, impl.ErrNoFrame) {
		t.Fatalf("empty queue: want ErrNoFrame, got %v", err)
	}
}

func TestSendTracksInflightCount(t *testing.T) {
	p := impl.NewTcpPipeline(pipelineConfig())
	conn := acquire(t, p, "8.8.8.8:53")
	t0 := time.Unix(1700000000, 0)
	sendQuery(t, p, conn, 0x0101, t0)
	if got := p.Inflight(conn); got != 1 {
		t.Fatalf("inflight = %d, want 1", got)
	}
	if _, err := p.OnFrame(conn, responseFrame(0x0101, "a.example.", 1, []byte("ok")), t0); err != nil {
		t.Fatalf("on frame: %v", err)
	}
	if got := p.Inflight(conn); got != 0 {
		t.Fatalf("inflight after response = %d, want 0", got)
	}
	if got := p.Stats().Sent; got != 1 {
		t.Fatalf("sent = %d, want 1", got)
	}
}

func TestSendRejectsUnknownConnection(t *testing.T) {
	p := impl.NewTcpPipeline(pipelineConfig())
	t0 := time.Unix(1700000000, 0)
	if _, err := p.Send(99, impl.Query{ID: 1, Name: "a.example.", QType: 1}, t0); !errors.Is(err, impl.ErrUnknownConnection) {
		t.Fatalf("want ErrUnknownConnection, got %v", err)
	}
}

func TestOnFrameDeliversMatchingResponse(t *testing.T) {
	p := impl.NewTcpPipeline(pipelineConfig())
	conn := acquire(t, p, "8.8.8.8:53")
	t0 := time.Unix(1700000000, 0)
	sendQuery(t, p, conn, 0x0abc, t0)
	resp, err := p.OnFrame(conn, responseFrame(0x0abc, "a.example.", 1, []byte("answer")), t0.Add(time.Millisecond))
	if err != nil {
		t.Fatalf("on frame: %v", err)
	}
	if resp.ID != 0x0abc {
		t.Fatalf("response id = %#x, want 0x0abc", resp.ID)
	}
	if resp.Question.Name != "a.example." || resp.Question.QType != 1 {
		t.Fatalf("response question = %+v", resp.Question)
	}
	if string(resp.Data) != "answer" {
		t.Fatalf("response data = %q, want answer", resp.Data)
	}
	if got := p.Stats().Delivered; got != 1 {
		t.Fatalf("delivered = %d, want 1", got)
	}
}

func TestOnFrameRejectsBadLengthPrefix(t *testing.T) {
	p := impl.NewTcpPipeline(pipelineConfig())
	conn := acquire(t, p, "8.8.8.8:53")
	t0 := time.Unix(1700000000, 0)
	if _, err := p.OnFrame(conn, []byte{0x00, 0x0a, 0x01, 0x02, 0x03}, t0); !errors.Is(err, impl.ErrBadFrame) {
		t.Fatalf("want ErrBadFrame, got %v", err)
	}
}

func TestOnFrameRejectsUnknownQueryID(t *testing.T) {
	p := impl.NewTcpPipeline(pipelineConfig())
	conn := acquire(t, p, "8.8.8.8:53")
	t0 := time.Unix(1700000000, 0)
	sendQuery(t, p, conn, 0x0101, t0)
	if _, err := p.OnFrame(conn, responseFrame(0x0202, "a.example.", 1, nil), t0); !errors.Is(err, impl.ErrUnknownQuery) {
		t.Fatalf("want ErrUnknownQuery, got %v", err)
	}
	if got := p.Inflight(conn); got != 1 {
		t.Fatalf("unknown response should not drop the query, inflight = %d", got)
	}
}

func TestCancelRemovesInflightQuery(t *testing.T) {
	p := impl.NewTcpPipeline(pipelineConfig())
	conn := acquire(t, p, "8.8.8.8:53")
	t0 := time.Unix(1700000000, 0)
	qid := sendQuery(t, p, conn, 0x0101, t0)
	if err := p.Cancel(conn, qid); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if got := p.Inflight(conn); got != 0 {
		t.Fatalf("inflight after cancel = %d, want 0", got)
	}
	if err := p.Cancel(conn, qid); !errors.Is(err, impl.ErrUnknownQuery) {
		t.Fatalf("second cancel: want ErrUnknownQuery, got %v", err)
	}
	if got := p.Stats().Cancelled; got != 1 {
		t.Fatalf("cancelled = %d, want 1", got)
	}
}

func TestCancelRejectsUnknownQuery(t *testing.T) {
	p := impl.NewTcpPipeline(pipelineConfig())
	conn := acquire(t, p, "8.8.8.8:53")
	if err := p.Cancel(conn, 424242); !errors.Is(err, impl.ErrUnknownQuery) {
		t.Fatalf("want ErrUnknownQuery, got %v", err)
	}
	if err := p.Cancel(7, 1); !errors.Is(err, impl.ErrUnknownConnection) {
		t.Fatalf("want ErrUnknownConnection, got %v", err)
	}
}

func TestReapClosesIdleConnection(t *testing.T) {
	p := impl.NewTcpPipeline(pipelineConfig())
	conn := acquire(t, p, "8.8.8.8:53")
	t0 := time.Unix(1700000000, 0)
	if got := p.Reap(t0.Add(31 * time.Second)); got != 1 {
		t.Fatalf("reaped = %d, want 1", got)
	}
	if _, err := p.Send(conn, impl.Query{ID: 1, Name: "a.example.", QType: 1}, t0); !errors.Is(err, impl.ErrUnknownConnection) {
		t.Fatalf("reaped conn should be gone, got %v", err)
	}
}

func TestReapKeepsRecentlyActiveConnection(t *testing.T) {
	p := impl.NewTcpPipeline(pipelineConfig())
	conn := acquire(t, p, "8.8.8.8:53")
	t0 := time.Unix(1700000000, 0)
	sendQuery(t, p, conn, 0x0101, t0)
	if _, err := p.OnFrame(conn, responseFrame(0x0101, "a.example.", 1, nil), t0); err != nil {
		t.Fatalf("on frame: %v", err)
	}
	if got := p.Reap(t0.Add(time.Second)); got != 0 {
		t.Fatalf("reaped = %d, want 0", got)
	}
	sendQuery(t, p, conn, 0x0102, t0.Add(2*time.Second))
}

func TestStatsCountsRequestsAndResponses(t *testing.T) {
	p := impl.NewTcpPipeline(pipelineConfig())
	conn := acquire(t, p, "8.8.8.8:53")
	t0 := time.Unix(1700000000, 0)
	first := sendQuery(t, p, conn, 0x0001, t0)
	sendQuery(t, p, conn, 0x0002, t0)
	if _, err := p.OnFrame(conn, responseFrame(0x0001, "a.example.", 1, nil), t0); err != nil {
		t.Fatalf("on frame: %v", err)
	}
	if err := p.Cancel(conn, first+1); err != nil {
		t.Fatalf("cancel second query: %v", err)
	}
	stats := p.Stats()
	if stats.Sent != 2 || stats.Delivered != 1 || stats.Cancelled != 1 {
		t.Fatalf("stats = %+v, want sent 2 delivered 1 cancelled 1", stats)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	cfg := pipelineConfig()
	p := impl.NewTcpPipeline(cfg)
	conn := acquire(t, p, "8.8.8.8:53")
	t0 := time.Unix(1700000000, 0)
	sendQuery(t, p, conn, 0x0101, t0)
	state, err := p.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if state.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", state.Version)
	}
	restored := impl.NewTcpPipeline(cfg)
	if err := restored.Restore(state); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.Inflight(conn); got != 1 {
		t.Fatalf("restored inflight = %d, want 1", got)
	}
	if got := restored.Stats().Sent; got != 1 {
		t.Fatalf("restored sent = %d, want 1", got)
	}
	if _, err := restored.OnFrame(conn, responseFrame(0x0101, "a.example.", 1, []byte("x")), t0); err != nil {
		t.Fatalf("on frame after restore: %v", err)
	}
	if got := restored.Inflight(conn); got != 0 {
		t.Fatalf("inflight after response = %d, want 0", got)
	}
}

func TestRestoreRejectsWrongVersion(t *testing.T) {
	p := impl.NewTcpPipeline(pipelineConfig())
	if err := p.Restore(impl.PipelineState{Version: 2}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}
