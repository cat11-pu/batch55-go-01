package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-sys-22"
)

func testUnit(accept bool, limit int) impl.UnitConfig {
	return impl.UnitConfig{
		ListenPath:     "/run/app/app.sock",
		Directory:      "/run/app",
		Accept:         accept,
		MaxConnections: limit,
		SocketMode:     0o600,
		DirectoryMode:  0o755,
		Owner:          "app",
	}
}

func mustStarted(t *testing.T, cfg impl.UnitConfig, paths map[string]impl.PathMeta) *impl.SocketAdmission {
	t.Helper()
	s := impl.NewSocketAdmission(cfg, paths)
	if err := s.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	return s
}

func TestStartRejectsEmptyListenPath(t *testing.T) {
	s := impl.NewSocketAdmission(impl.UnitConfig{Accept: true, MaxConnections: 1}, nil)
	if err := s.Start(); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
	if got := s.OpenFDs(); got != 0 {
		t.Fatalf("open fds = %d, want 0", got)
	}
	if _, ok := s.Listener(); ok {
		t.Fatal("listener should be absent")
	}
}

func TestStartCreatesListenerOnce(t *testing.T) {
	s := mustStarted(t, testUnit(true, 2), nil)
	fd, ok := s.Listener()
	if !ok || fd == "" {
		t.Fatalf("listener = %q ok=%v", fd, ok)
	}
	if got := s.OpenFDs(); got != 1 {
		t.Fatalf("open fds = %d, want 1", got)
	}
	if got := s.Unit().SocketMode; got != 0o600 {
		t.Fatalf("socket mode = %o, want 600", got)
	}
	if err := s.Start(); !errors.Is(err, impl.ErrAlreadyStarted) {
		t.Fatalf("second start: want ErrAlreadyStarted, got %v", err)
	}
}

func TestAcceptBeforeStart(t *testing.T) {
	s := impl.NewSocketAdmission(testUnit(true, 2), nil)
	if _, err := s.Accept("10.0.0.1"); !errors.Is(err, impl.ErrNotStarted) {
		t.Fatalf("want ErrNotStarted, got %v", err)
	}
	if got := s.Queued(); got != 0 {
		t.Fatalf("queued = %d, want 0", got)
	}
}

func TestPerConnectionInstancesOccupySlots(t *testing.T) {
	s := mustStarted(t, testUnit(true, 3), nil)
	first, err := s.Accept("10.0.0.1")
	if err != nil {
		t.Fatalf("accept first: %v", err)
	}
	second, err := s.Accept("10.0.0.2")
	if err != nil {
		t.Fatalf("accept second: %v", err)
	}
	if first == "" || second == "" || first == second {
		t.Fatalf("instance ids = %q, %q", first, second)
	}
	active := s.ActiveInstances()
	if len(active) != 2 || active[0].Peer != "10.0.0.1" || active[1].Peer != "10.0.0.2" {
		t.Fatalf("active = %+v", active)
	}
	if got := s.OpenFDs(); got != 3 {
		t.Fatalf("open fds = %d, want 3", got)
	}
	stats := s.Stats()
	if stats.Accepted != 2 || stats.Instances != 2 || stats.OpenFDs != 3 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestPerConnectionLimitRejects(t *testing.T) {
	s := mustStarted(t, testUnit(true, 2), nil)
	if _, err := s.Accept("10.0.0.1"); err != nil {
		t.Fatalf("accept first: %v", err)
	}
	if _, err := s.Accept("10.0.0.2"); err != nil {
		t.Fatalf("accept second: %v", err)
	}
	if _, err := s.Accept("10.0.0.3"); !errors.Is(err, impl.ErrTooManyConnections) {
		t.Fatalf("want ErrTooManyConnections, got %v", err)
	}
	if got := len(s.ActiveInstances()); got != 2 {
		t.Fatalf("active = %d, want 2", got)
	}
	if got := s.Rejected(); got != 1 {
		t.Fatalf("rejected = %d, want 1", got)
	}
	if got := s.Stats().Accepted; got != 2 {
		t.Fatalf("accepted = %d, want 2", got)
	}
}

func TestCloseInstanceReleasesSlot(t *testing.T) {
	s := mustStarted(t, testUnit(true, 2), nil)
	first, _ := s.Accept("10.0.0.1")
	if _, err := s.Accept("10.0.0.2"); err != nil {
		t.Fatalf("accept second: %v", err)
	}
	if err := s.CloseInstance(first); err != nil {
		t.Fatalf("close: %v", err)
	}
	if got := len(s.ActiveInstances()); got != 1 {
		t.Fatalf("active = %d, want 1", got)
	}
	if got := s.OpenFDs(); got != 2 {
		t.Fatalf("open fds = %d, want 2", got)
	}
	if _, err := s.Accept("10.0.0.3"); err != nil {
		t.Fatalf("accept after close: %v", err)
	}
	if got := s.OpenFDs(); got != 3 {
		t.Fatalf("open fds = %d, want 3", got)
	}
}

func TestCloseUnknownInstance(t *testing.T) {
	s := mustStarted(t, testUnit(true, 2), nil)
	if _, err := s.Accept("10.0.0.1"); err != nil {
		t.Fatalf("accept: %v", err)
	}
	if err := s.CloseInstance("inst-99"); !errors.Is(err, impl.ErrUnknownInstance) {
		t.Fatalf("want ErrUnknownInstance, got %v", err)
	}
}

func TestSingleModeQueuesConnections(t *testing.T) {
	s := mustStarted(t, testUnit(false, 5), nil)
	for _, peer := range []string{"10.0.0.1", "10.0.0.2", "10.0.0.3"} {
		id, err := s.Accept(peer)
		if err != nil {
			t.Fatalf("accept %s: %v", peer, err)
		}
		if id != "service" {
			t.Fatalf("instance id = %q, want service", id)
		}
	}
	if got := s.Queued(); got != 3 {
		t.Fatalf("queued = %d, want 3", got)
	}
	if got := s.Rejected(); got != 0 {
		t.Fatalf("rejected = %d, want 0", got)
	}
	if got := s.OpenFDs(); got != 1 {
		t.Fatalf("open fds = %d, want 1", got)
	}
}

func TestTakeQueuedFIFO(t *testing.T) {
	s := mustStarted(t, testUnit(false, 5), nil)
	if _, err := s.Accept("10.0.0.1"); err != nil {
		t.Fatalf("accept first: %v", err)
	}
	if _, err := s.Accept("10.0.0.2"); err != nil {
		t.Fatalf("accept second: %v", err)
	}
	peer, ok := s.TakeQueued()
	if !ok || peer != "10.0.0.1" {
		t.Fatalf("first take = %q ok=%v", peer, ok)
	}
	peer, ok = s.TakeQueued()
	if !ok || peer != "10.0.0.2" {
		t.Fatalf("second take = %q ok=%v", peer, ok)
	}
	if _, ok := s.TakeQueued(); ok {
		t.Fatal("third take should be empty")
	}
	if got := s.Queued(); got != 0 {
		t.Fatalf("queued = %d, want 0", got)
	}
	if got := s.Stats().Dispatched; got != 2 {
		t.Fatalf("dispatched = %d, want 2", got)
	}
}

func TestSingleModeCloseRejected(t *testing.T) {
	s := mustStarted(t, testUnit(false, 5), nil)
	if _, err := s.Accept("10.0.0.1"); err != nil {
		t.Fatalf("accept: %v", err)
	}
	if err := s.CloseInstance("service"); !errors.Is(err, impl.ErrWrongMode) {
		t.Fatalf("want ErrWrongMode, got %v", err)
	}
}

func TestExistingPathSameOwnerAccepted(t *testing.T) {
	paths := map[string]impl.PathMeta{
		"/run/app":          {Owner: "app", Mode: 0o755, IsDir: true},
		"/run/app/app.sock": {Owner: "app", Mode: 0o600},
	}
	s := mustStarted(t, testUnit(true, 2), paths)
	if _, ok := s.Listener(); !ok {
		t.Fatal("listener should exist")
	}
}

func TestExistingPathIsDirectory(t *testing.T) {
	paths := map[string]impl.PathMeta{
		"/run/app/app.sock": {Owner: "app", IsDir: true},
	}
	s := impl.NewSocketAdmission(testUnit(true, 2), paths)
	if err := s.Start(); !errors.Is(err, impl.ErrPathIsDirectory) {
		t.Fatalf("want ErrPathIsDirectory, got %v", err)
	}
	if _, ok := s.Listener(); ok {
		t.Fatal("listener must not be created")
	}
	if _, ok := paths["/run/app/app.sock"]; !ok {
		t.Fatal("existing path must be retained")
	}
}

func TestStatsAfterClose(t *testing.T) {
	s := mustStarted(t, testUnit(true, 3), nil)
	first, _ := s.Accept("10.0.0.1")
	if _, err := s.Accept("10.0.0.2"); err != nil {
		t.Fatalf("accept second: %v", err)
	}
	if err := s.CloseInstance(first); err != nil {
		t.Fatalf("close: %v", err)
	}
	stats := s.Stats()
	if stats.Accepted != 2 || stats.Instances != 1 || stats.OpenFDs != 2 || stats.Queued != 0 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	s := mustStarted(t, testUnit(true, 2), nil)
	if _, err := s.Accept("10.0.0.1"); err != nil {
		t.Fatalf("accept first: %v", err)
	}
	if _, err := s.Accept("10.0.0.2"); err != nil {
		t.Fatalf("accept second: %v", err)
	}
	if _, err := s.Accept("10.0.0.3"); !errors.Is(err, impl.ErrTooManyConnections) {
		t.Fatalf("want ErrTooManyConnections, got %v", err)
	}
	snap := s.Snapshot()

	other := impl.NewSocketAdmission(snap.Config, nil)
	if err := other.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if other.Stats() != s.Stats() {
		t.Fatalf("stats = %+v, want %+v", other.Stats(), s.Stats())
	}
	a, b := s.ActiveInstances(), other.ActiveInstances()
	if len(a) != len(b) {
		t.Fatalf("active = %+v, want %+v", b, a)
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("instance %d = %+v, want %+v", i, b[i], a[i])
		}
	}
	first := b[0].ID
	if err := other.CloseInstance(first); err != nil {
		t.Fatalf("close after restore: %v", err)
	}
	if got := len(other.ActiveInstances()); got != 1 {
		t.Fatalf("active after close = %d, want 1", got)
	}
}

func TestRestoreRejectsBadVersion(t *testing.T) {
	s := mustStarted(t, testUnit(true, 2), nil)
	snap := s.Snapshot()
	snap.Version = 2
	if err := s.Restore(snap); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("version 2: want ErrInvalidInput, got %v", err)
	}
	snap = s.Snapshot()
	snap.ListenerFD = ""
	if err := s.Restore(snap); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("started without listener: want ErrInvalidInput, got %v", err)
	}
}
