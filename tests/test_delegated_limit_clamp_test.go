package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch55-go-sys-10"
)

func TestAddGroupRequiresExistingParent(t *testing.T) {
	c := impl.NewDelegatedLimitClamp()
	if err := c.AddGroup("/a", false); err != nil {
		t.Fatalf("add /a: %v", err)
	}
	if err := c.AddGroup("/a/b", false); err != nil {
		t.Fatalf("add /a/b: %v", err)
	}
	if err := c.AddGroup("/x/y", false); !errors.Is(err, impl.ErrUnknownGroup) {
		t.Fatalf("want ErrUnknownGroup, got %v", err)
	}
	if err := c.AddGroup("/a", false); !errors.Is(err, impl.ErrDuplicateGroup) {
		t.Fatalf("want ErrDuplicateGroup, got %v", err)
	}
}

func TestAddGroupRejectsBadPath(t *testing.T) {
	c := impl.NewDelegatedLimitClamp()
	for _, p := range []string{"", "a", "/a/"} {
		if err := c.AddGroup(p, false); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("%q: want ErrInvalidInput, got %v", p, err)
		}
	}
}

func TestGroupsReturnsSortedPaths(t *testing.T) {
	c := impl.NewDelegatedLimitClamp()
	if err := c.AddGroup("/a", false); err != nil {
		t.Fatalf("add /a: %v", err)
	}
	if err := c.AddGroup("/a/b", false); err != nil {
		t.Fatalf("add /a/b: %v", err)
	}
	want := []string{"/", "/a", "/a/b"}
	if got := c.Groups(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Groups() = %v, want %v", got, want)
	}
}

func TestSetProtectedUnknownGroup(t *testing.T) {
	c := impl.NewDelegatedLimitClamp()
	if err := c.SetProtected("/nope", true); !errors.Is(err, impl.ErrUnknownGroup) {
		t.Fatalf("want ErrUnknownGroup, got %v", err)
	}
}

func TestWriteMemoryMaxStoresFiniteLimit(t *testing.T) {
	c := impl.NewDelegatedLimitClamp()
	if err := c.AddGroup("/a", false); err != nil {
		t.Fatalf("add /a: %v", err)
	}
	if err := c.WriteMemoryMax("/a", "1073741824"); err != nil {
		t.Fatalf("write limit: %v", err)
	}
	limit, unlimited, err := c.EffectiveMemory("/a")
	if err != nil {
		t.Fatalf("effective: %v", err)
	}
	if unlimited || limit != 1073741824 {
		t.Fatalf("effective = (%d, %v), want (1073741824, false)", limit, unlimited)
	}
}

func TestWriteMemoryMaxRejectsBadNumber(t *testing.T) {
	c := impl.NewDelegatedLimitClamp()
	if err := c.AddGroup("/a", false); err != nil {
		t.Fatalf("add /a: %v", err)
	}
	for _, v := range []string{"1G", "", "-1"} {
		if err := c.WriteMemoryMax("/a", v); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("%q: want ErrInvalidInput, got %v", v, err)
		}
	}
	if _, unlimited, err := c.EffectiveMemory("/a"); err != nil || !unlimited {
		t.Fatalf("group changed after rejected writes: unlimited=%v err=%v", unlimited, err)
	}
}

func TestWriteMemoryMaxRejectsAboveAncestor(t *testing.T) {
	c := impl.NewDelegatedLimitClamp()
	if err := c.AddGroup("/p", true); err != nil {
		t.Fatalf("add /p: %v", err)
	}
	if err := c.WriteMemoryMax("/p", "1073741824"); err != nil {
		t.Fatalf("write /p: %v", err)
	}
	if err := c.AddGroup("/p/c", false); err != nil {
		t.Fatalf("add /p/c: %v", err)
	}
	if err := c.WriteMemoryMax("/p/c", "2147483648"); !errors.Is(err, impl.ErrLimitAboveAncestor) {
		t.Fatalf("want ErrLimitAboveAncestor, got %v", err)
	}
	if got := c.Violations(); got != 1 {
		t.Fatalf("Violations = %d, want 1", got)
	}
	limit, unlimited, err := c.EffectiveMemory("/p/c")
	if err != nil {
		t.Fatalf("effective: %v", err)
	}
	if unlimited || limit != 1073741824 {
		t.Fatalf("effective = (%d, %v), want (1073741824, false)", limit, unlimited)
	}
}

func TestWriteMemoryMaxBelowAncestorAllowed(t *testing.T) {
	c := impl.NewDelegatedLimitClamp()
	if err := c.AddGroup("/q", true); err != nil {
		t.Fatalf("add /q: %v", err)
	}
	if err := c.WriteMemoryMax("/q", "2147483648"); err != nil {
		t.Fatalf("write /q: %v", err)
	}
	if err := c.AddGroup("/q/d", false); err != nil {
		t.Fatalf("add /q/d: %v", err)
	}
	if err := c.WriteMemoryMax("/q/d", "1073741824"); err != nil {
		t.Fatalf("write /q/d: %v", err)
	}
	limit, unlimited, err := c.EffectiveMemory("/q/d")
	if err != nil {
		t.Fatalf("effective: %v", err)
	}
	if unlimited || limit != 1073741824 {
		t.Fatalf("effective = (%d, %v), want (1073741824, false)", limit, unlimited)
	}
}

func TestViolationsCountsRejections(t *testing.T) {
	c := impl.NewDelegatedLimitClamp()
	if err := c.AddGroup("/p", true); err != nil {
		t.Fatalf("add /p: %v", err)
	}
	if err := c.WriteMemoryMax("/p", "1073741824"); err != nil {
		t.Fatalf("write /p: %v", err)
	}
	if err := c.AddGroup("/p/c", false); err != nil {
		t.Fatalf("add /p/c: %v", err)
	}
	for i := 0; i < 3; i++ {
		if err := c.WriteMemoryMax("/p/c", "4294967296"); !errors.Is(err, impl.ErrLimitAboveAncestor) {
			t.Fatalf("rejection %d: got %v", i, err)
		}
	}
	if got := c.Violations(); got != 3 {
		t.Fatalf("Violations = %d, want 3", got)
	}
}

func TestEffectiveMemoryOfLoneGroup(t *testing.T) {
	c := impl.NewDelegatedLimitClamp()
	if err := c.AddGroup("/a", false); err != nil {
		t.Fatalf("add /a: %v", err)
	}
	if err := c.WriteMemoryMax("/a", "536870912"); err != nil {
		t.Fatalf("write /a: %v", err)
	}
	limit, unlimited, err := c.EffectiveMemory("/a")
	if err != nil {
		t.Fatalf("effective: %v", err)
	}
	if unlimited || limit != 536870912 {
		t.Fatalf("effective = (%d, %v), want (536870912, false)", limit, unlimited)
	}
}

func TestEffectiveMemoryUnlimitedGroup(t *testing.T) {
	c := impl.NewDelegatedLimitClamp()
	if err := c.AddGroup("/a", false); err != nil {
		t.Fatalf("add /a: %v", err)
	}
	_, unlimited, err := c.EffectiveMemory("/a")
	if err != nil {
		t.Fatalf("effective: %v", err)
	}
	if !unlimited {
		t.Fatalf("fresh group reported a finite limit")
	}
	if _, rootUnlimited, err := c.EffectiveMemory("/"); err != nil || !rootUnlimited {
		t.Fatalf("root not unlimited: %v %v", rootUnlimited, err)
	}
}

func TestAddTaskIncrementsUsage(t *testing.T) {
	c := impl.NewDelegatedLimitClamp()
	if err := c.AddGroup("/a", false); err != nil {
		t.Fatalf("add /a: %v", err)
	}
	if err := c.AddTask("t1", "/a", 104857600); err != nil {
		t.Fatalf("add t1: %v", err)
	}
	if err := c.AddTask("t2", "/a", 52428800); err != nil {
		t.Fatalf("add t2: %v", err)
	}
	if got := c.Usage("/a"); got != 157286400 {
		t.Fatalf("Usage = %d, want 157286400", got)
	}
	if got, ok := c.TaskGroup("t1"); !ok || got != "/a" {
		t.Fatalf("TaskGroup(t1) = %q,%v", got, ok)
	}
}

func TestAddTaskValidation(t *testing.T) {
	c := impl.NewDelegatedLimitClamp()
	if err := c.AddTask("t1", "/nope", 1); !errors.Is(err, impl.ErrUnknownGroup) {
		t.Fatalf("want ErrUnknownGroup, got %v", err)
	}
	if err := c.AddGroup("/a", false); err != nil {
		t.Fatalf("add /a: %v", err)
	}
	if err := c.AddTask("t1", "/a", 1); err != nil {
		t.Fatalf("add t1: %v", err)
	}
	if err := c.AddTask("t1", "/a", 1); !errors.Is(err, impl.ErrDuplicateTask) {
		t.Fatalf("want ErrDuplicateTask, got %v", err)
	}
}

func TestMoveTaskUpdatesMembership(t *testing.T) {
	c := impl.NewDelegatedLimitClamp()
	if err := c.AddGroup("/a", false); err != nil {
		t.Fatalf("add /a: %v", err)
	}
	if err := c.AddGroup("/b", false); err != nil {
		t.Fatalf("add /b: %v", err)
	}
	if err := c.AddTask("t1", "/a", 4096); err != nil {
		t.Fatalf("add t1: %v", err)
	}
	if err := c.MoveTask("t1", "/b"); err != nil {
		t.Fatalf("move t1: %v", err)
	}
	if got, ok := c.TaskGroup("t1"); !ok || got != "/b" {
		t.Fatalf("TaskGroup(t1) = %q,%v after move", got, ok)
	}
}

func TestMoveTaskValidation(t *testing.T) {
	c := impl.NewDelegatedLimitClamp()
	if err := c.AddGroup("/a", false); err != nil {
		t.Fatalf("add /a: %v", err)
	}
	if err := c.AddTask("t1", "/a", 4096); err != nil {
		t.Fatalf("add t1: %v", err)
	}
	if err := c.MoveTask("ghost", "/a"); !errors.Is(err, impl.ErrUnknownTask) {
		t.Fatalf("want ErrUnknownTask, got %v", err)
	}
	if err := c.MoveTask("t1", "/zz"); !errors.Is(err, impl.ErrUnknownGroup) {
		t.Fatalf("want ErrUnknownGroup, got %v", err)
	}
}
