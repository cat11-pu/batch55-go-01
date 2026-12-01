package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch55-go-sys-16"
)

func TestCreateAndGet(t *testing.T) {
	b := impl.NewDeviceIdentityBinding()
	if err := b.Create("data", "u1"); err != nil {
		t.Fatalf("create: %v", err)
	}
	dev, ok := b.Get("data")
	if !ok {
		t.Fatalf("device not found")
	}
	if dev.Name != "data" || dev.UUID != "u1" {
		t.Fatalf("unexpected device: %+v", dev)
	}
}

func TestCreateRejectsEmptyInput(t *testing.T) {
	b := impl.NewDeviceIdentityBinding()
	if err := b.Create("", "u1"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty name: want ErrInvalidInput, got %v", err)
	}
	if err := b.Create("data", ""); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty uuid: want ErrInvalidInput, got %v", err)
	}
}

func TestCreateRejectsDuplicateName(t *testing.T) {
	b := impl.NewDeviceIdentityBinding()
	if err := b.Create("data", "u1"); err != nil {
		t.Fatalf("first create: %v", err)
	}
	if err := b.Create("data", "u2"); !errors.Is(err, impl.ErrNameBusy) {
		t.Fatalf("want ErrNameBusy, got %v", err)
	}
}

func TestCreateRejectsDuplicateUUID(t *testing.T) {
	b := impl.NewDeviceIdentityBinding()
	if err := b.Create("a", "u1"); err != nil {
		t.Fatalf("create a: %v", err)
	}
	if err := b.Create("b", "u1"); !errors.Is(err, impl.ErrUuidTaken) {
		t.Fatalf("want ErrUuidTaken, got %v", err)
	}
}

func TestOpenReturnsDevice(t *testing.T) {
	b := impl.NewDeviceIdentityBinding()
	if err := b.Create("data", "u1"); err != nil {
		t.Fatalf("create: %v", err)
	}
	dev, err := b.Open("data", "u1")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if dev.Name != "data" || dev.UUID != "u1" {
		t.Fatalf("unexpected device: %+v", dev)
	}
	if got := b.OpenCount("data"); got != 1 {
		t.Fatalf("OpenCount = %d, want 1", got)
	}
}

func TestOpenUnknownName(t *testing.T) {
	b := impl.NewDeviceIdentityBinding()
	if _, err := b.Open("ghost", "u1"); !errors.Is(err, impl.ErrUnknownName) {
		t.Fatalf("want ErrUnknownName, got %v", err)
	}
}

func TestOpenRejectsEmptyInput(t *testing.T) {
	b := impl.NewDeviceIdentityBinding()
	if _, err := b.Open("", "u1"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty name: want ErrInvalidInput, got %v", err)
	}
	if _, err := b.Open("data", ""); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty uuid: want ErrInvalidInput, got %v", err)
	}
}

func TestDeleteRemovesActiveDevice(t *testing.T) {
	b := impl.NewDeviceIdentityBinding()
	if err := b.Create("data", "u1"); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := b.Delete("data"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, ok := b.Get("data"); ok {
		t.Fatalf("device still present after delete")
	}
	if got := b.List(); len(got) != 0 {
		t.Fatalf("List = %+v after delete", got)
	}
}

func TestDeleteUnknownName(t *testing.T) {
	b := impl.NewDeviceIdentityBinding()
	if err := b.Delete("ghost"); !errors.Is(err, impl.ErrUnknownName) {
		t.Fatalf("want ErrUnknownName, got %v", err)
	}
	if err := b.Create("data", "u1"); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := b.Delete("data"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := b.Delete("data"); !errors.Is(err, impl.ErrUnknownName) {
		t.Fatalf("second delete: want ErrUnknownName, got %v", err)
	}
}

func TestListSortedByName(t *testing.T) {
	b := impl.NewDeviceIdentityBinding()
	if err := b.Create("beta", "u2"); err != nil {
		t.Fatalf("create beta: %v", err)
	}
	if err := b.Create("alpha", "u1"); err != nil {
		t.Fatalf("create alpha: %v", err)
	}
	got := b.List()
	if len(got) != 2 || got[0].Name != "alpha" || got[1].Name != "beta" {
		t.Fatalf("unexpected list: %+v", got)
	}
}

func TestSetGeometryStoresValues(t *testing.T) {
	b := impl.NewDeviceIdentityBinding()
	if err := b.Create("data", "u1"); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := b.SetGeometry("data", 1099511627776, "SN-1"); err != nil {
		t.Fatalf("set geometry: %v", err)
	}
	dev, ok := b.Get("data")
	if !ok {
		t.Fatalf("device not found")
	}
	if dev.Size != 1099511627776 || dev.Serial != "SN-1" {
		t.Fatalf("unexpected geometry: %+v", dev)
	}
	if err := b.SetGeometry("ghost", 1, "x"); !errors.Is(err, impl.ErrUnknownName) {
		t.Fatalf("want ErrUnknownName, got %v", err)
	}
}

func TestUUIDsSortedAndDeduped(t *testing.T) {
	b := impl.NewDeviceIdentityBinding()
	if err := b.Create("a", "u1"); err != nil {
		t.Fatalf("create a: %v", err)
	}
	if err := b.Create("b", "u2"); err != nil {
		t.Fatalf("create b: %v", err)
	}
	want := []string{"u1", "u2"}
	if got := b.UUIDs(); !reflect.DeepEqual(got, want) {
		t.Fatalf("UUIDs() = %v, want %v", got, want)
	}
}

func TestOpenCountAccumulates(t *testing.T) {
	b := impl.NewDeviceIdentityBinding()
	if err := b.Create("data", "u1"); err != nil {
		t.Fatalf("create: %v", err)
	}
	for i := 0; i < 3; i++ {
		if _, err := b.Open("data", "u1"); err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
	}
	if got := b.OpenCount("data"); got != 3 {
		t.Fatalf("OpenCount = %d, want 3", got)
	}
}

func TestSnapshotRoundTrip(t *testing.T) {
	src := impl.NewDeviceIdentityBinding()
	if err := src.Create("data", "u1"); err != nil {
		t.Fatalf("create data: %v", err)
	}
	if err := src.Create("logs", "u2"); err != nil {
		t.Fatalf("create logs: %v", err)
	}
	if _, err := src.Open("data", "u1"); err != nil {
		t.Fatalf("open: %v", err)
	}
	snap := src.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	dst := impl.NewDeviceIdentityBinding()
	if err := dst.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := len(dst.List()); got != 2 {
		t.Fatalf("restored devices = %d, want 2", got)
	}
	if got := dst.OpenCount("data"); got != 1 {
		t.Fatalf("restored OpenCount = %d, want 1", got)
	}
}

func TestRestoreRejectsUnsupportedVersion(t *testing.T) {
	b := impl.NewDeviceIdentityBinding()
	if err := b.Restore(impl.BindingSnapshot{Version: 2}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}
