package task

import (
	"errors"
	"math"
	"reflect"
	"testing"

	impl "gsb/batch55-go-gfx-18"
)

func TestNewSortKeyDefaults(t *testing.T) {
	s := impl.NewSortKeyBatch(impl.CamConfig{})
	if math.Abs(s.Near()-0.1) > 1e-12 || math.Abs(s.Far()-1000) > 1e-12 {
		t.Fatalf("camera = (%v,%v), want (0.1,1000)", s.Near(), s.Far())
	}
	if s.BlockSize() != 256 {
		t.Fatalf("block size = %d, want 256", s.BlockSize())
	}
}

func TestSetCameraRejectsInvalid(t *testing.T) {
	s := impl.NewSortKeyBatch(impl.CamConfig{})
	for _, c := range [][2]float64{{0, 10}, {-1, 10}, {5, 5}, {10, 1}, {math.NaN(), 10}} {
		if err := s.SetCamera(c[0], c[1]); !errors.Is(err, impl.ErrInvalidCamera) {
			t.Fatalf("camera %v: want ErrInvalidCamera, got %v", c, err)
		}
	}
}

func TestSetCameraAcceptsAndEndpoints(t *testing.T) {
	s := impl.NewSortKeyBatch(impl.CamConfig{})
	if err := s.SetCamera(1, 100); err != nil {
		t.Fatalf("set camera: %v", err)
	}
	if s.Quantize(1) != 0 {
		t.Fatalf("bucket at near = %d, want 0", s.Quantize(1))
	}
	if s.Quantize(100) != 255 {
		t.Fatalf("bucket at far = %d, want 255", s.Quantize(100))
	}
}

func TestQuantizeRangeAndSpread(t *testing.T) {
	s := impl.NewSortKeyBatch(impl.CamConfig{Near: 0.1, Far: 1000})
	depths := []float64{0.2, 1, 5, 20, 100, 500}
	seen := map[uint32]bool{}
	for _, d := range depths {
		q := s.Quantize(d)
		if q > 255 {
			t.Fatalf("bucket(%v) = %d out of range", d, q)
		}
		seen[q] = true
	}
	if len(seen) < 2 {
		t.Fatalf("buckets collapsed: %v", seen)
	}
}

func TestQuantizeMonotoneAcrossRange(t *testing.T) {
	s := impl.NewSortKeyBatch(impl.CamConfig{Near: 0.1, Far: 1000})
	q1 := s.Quantize(0.1)
	q2 := s.Quantize(10)
	q3 := s.Quantize(1000)
	if q1 != 0 || q3 != 255 {
		t.Fatalf("endpoints = %d,%d, want 0,255", q1, q3)
	}
	if !(q2 > q1) {
		t.Fatalf("bucket at 10 = %d, want > %d", q2, q1)
	}
}

func TestPackLayout(t *testing.T) {
	s := impl.NewSortKeyBatch(impl.CamConfig{})
	if got := s.Pack(2, 3, 4); got != 0x04020003 {
		t.Fatalf("pack = %#08x, want 0x04020003", got)
	}
}

func TestPackWrapsFields(t *testing.T) {
	s := impl.NewSortKeyBatch(impl.CamConfig{})
	if got := s.Pack(260, 65540, 255); got != 0xFF040004 {
		t.Fatalf("pack = %#08x, want 0xFF040004", got)
	}
}

func TestSortEmptyReturnsNonNil(t *testing.T) {
	s := impl.NewSortKeyBatch(impl.CamConfig{})
	order, err := s.Sort(nil)
	if err != nil {
		t.Fatalf("sort empty: %v", err)
	}
	if order == nil || len(order) != 0 {
		t.Fatalf("order = %#v", order)
	}
	if s.Stats() != (impl.SortStats{}) {
		t.Fatalf("stats = %+v", s.Stats())
	}
}

func TestSortOrdersByKey(t *testing.T) {
	s := impl.NewSortKeyBatch(impl.CamConfig{Near: 1, Far: 100})
	in := []impl.Particle{
		{Depth: 100, Emitter: 1, Seq: 0},
		{Depth: 1, Emitter: 1, Seq: 1},
		{Depth: 10, Emitter: 1, Seq: 2},
	}
	order, err := s.Sort(in)
	if err != nil {
		t.Fatalf("sort: %v", err)
	}
	if !reflect.DeepEqual(order, []int{1, 2, 0}) {
		t.Fatalf("order = %v, want [1 2 0]", order)
	}
}

func TestSortDoesNotMutateInput(t *testing.T) {
	s := impl.NewSortKeyBatch(impl.CamConfig{Near: 1, Far: 100})
	in := []impl.Particle{
		{Depth: 50, Emitter: 2, Seq: 1, Tag: "a"},
		{Depth: 2, Emitter: 1, Seq: 0, Tag: "b"},
		{Depth: 20, Emitter: 3, Seq: 2, Tag: "c"},
	}
	before := append([]impl.Particle(nil), in...)
	if _, err := s.Sort(in); err != nil {
		t.Fatalf("sort: %v", err)
	}
	if !reflect.DeepEqual(in, before) {
		t.Fatalf("input mutated: %+v", in)
	}
}

func TestSortIdempotentAndOrderIsCopy(t *testing.T) {
	s := impl.NewSortKeyBatch(impl.CamConfig{Near: 1, Far: 100})
	in := []impl.Particle{
		{Depth: 40, Emitter: 1, Seq: 0},
		{Depth: 4, Emitter: 1, Seq: 1},
		{Depth: 12, Emitter: 2, Seq: 2},
	}
	first, err := s.Sort(in)
	if err != nil {
		t.Fatalf("first sort: %v", err)
	}
	second, err := s.Sort(in)
	if err != nil {
		t.Fatalf("second sort: %v", err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("sort not idempotent: %v vs %v", first, second)
	}
	copied := s.Order()
	if len(copied) != len(first) {
		t.Fatalf("order len = %d", len(copied))
	}
	copied[0] = 99
	again := s.Order()
	if again[0] == 99 {
		t.Fatal("Order exposed internal slice")
	}
}

func TestKeyAtMatchesPackedKey(t *testing.T) {
	s := impl.NewSortKeyBatch(impl.CamConfig{Near: 1, Far: 100})
	in := []impl.Particle{
		{Depth: 80, Emitter: 2, Seq: 5},
		{Depth: 2, Emitter: 1, Seq: 7},
	}
	if _, err := s.Sort(in); err != nil {
		t.Fatalf("sort: %v", err)
	}
	key, ok := s.KeyAt(0)
	if !ok {
		t.Fatal("KeyAt(0) not ok")
	}
	p := in[1]
	want := s.Pack(p.Emitter, p.Seq, s.Quantize(p.Depth))
	if key != want {
		t.Fatalf("key = %#08x, want %#08x", key, want)
	}
	if _, ok := s.KeyAt(2); ok {
		t.Fatal("KeyAt(2) should be false")
	}
}

func TestSetBlockSizeValidation(t *testing.T) {
	s := impl.NewSortKeyBatch(impl.CamConfig{})
	for _, bad := range []int{1, 0, -3, 5000} {
		if err := s.SetBlockSize(bad); !errors.Is(err, impl.ErrInvalidBlockSize) {
			t.Fatalf("block %d: want ErrInvalidBlockSize, got %v", bad, err)
		}
	}
	if err := s.SetBlockSize(32); err != nil {
		t.Fatalf("valid block: %v", err)
	}
	if s.BlockSize() != 32 {
		t.Fatalf("block size = %d", s.BlockSize())
	}
}

func TestStatsAfterSort(t *testing.T) {
	s := impl.NewSortKeyBatch(impl.CamConfig{Near: 1, Far: 100})
	if err := s.SetBlockSize(2); err != nil {
		t.Fatalf("block: %v", err)
	}
	in := []impl.Particle{
		{Depth: 50, Emitter: 1, Seq: 0},
		{Depth: 40, Emitter: 1, Seq: 1},
		{Depth: 30, Emitter: 2, Seq: 2},
		{Depth: 20, Emitter: 2, Seq: 3},
		{Depth: 10, Emitter: 3, Seq: 4},
	}
	if _, err := s.Sort(in); err != nil {
		t.Fatalf("sort: %v", err)
	}
	st := s.Stats()
	if st.Particles != 5 || st.Blocks != 3 || st.Emitters != 3 {
		t.Fatalf("stats = %+v", st)
	}
}

func TestSortRejectsNaNDepth(t *testing.T) {
	s := impl.NewSortKeyBatch(impl.CamConfig{})
	_, err := s.Sort([]impl.Particle{{Depth: math.NaN()}})
	if !errors.Is(err, impl.ErrInvalidDepth) {
		t.Fatalf("want ErrInvalidDepth, got %v", err)
	}
}
