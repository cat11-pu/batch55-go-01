package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-sys-24"
)

func mustInstancePolicy(t *testing.T, rows ...impl.PolicyRow) *impl.InstancePolicy {
	t.Helper()
	p := impl.NewInstancePolicy()
	for _, row := range rows {
		if err := p.AddPolicy(row); err != nil {
			t.Fatalf("add policy %+v: %v", row, err)
		}
	}
	return p
}

func testSession(id, user string) impl.SessionInfo {
	return impl.SessionInfo{ID: id, User: user, HomeDir: "/home/" + user}
}

func TestAddPolicyRejectsInvalidRow(t *testing.T) {
	p := impl.NewInstancePolicy()
	if err := p.AddPolicy(impl.PolicyRow{}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty row: want ErrInvalidInput, got %v", err)
	}
	if err := p.AddPolicy(impl.PolicyRow{PolicyDir: "/policies/home", InstancePrefix: "/srv/%u", Method: "group"}); !errors.Is(err, impl.ErrUnknownMethod) {
		t.Fatalf("unknown method: want ErrUnknownMethod, got %v", err)
	}
	if err := p.AddPolicy(impl.PolicyRow{PolicyDir: "/policies/home", Method: "user"}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("missing prefix: want ErrInvalidInput, got %v", err)
	}
	if got := len(p.Policies()); got != 0 {
		t.Fatalf("policies = %d, want 0", got)
	}
}

func TestAddPolicyKeepsOrderAndCopiesUsers(t *testing.T) {
	users := []string{"alice", "bob"}
	p := impl.NewInstancePolicy()
	if err := p.AddPolicy(impl.PolicyRow{PolicyDir: "/policies/a", InstancePrefix: "/srv/%u", Method: "user", Users: users}); err != nil {
		t.Fatalf("add first: %v", err)
	}
	if err := p.AddPolicy(impl.PolicyRow{PolicyDir: "/policies/b", InstancePrefix: "/srv/%u", Method: "level"}); err != nil {
		t.Fatalf("add second: %v", err)
	}
	users[0] = "mallory"
	rows := p.Policies()
	if len(rows) != 2 {
		t.Fatalf("policies = %d, want 2", len(rows))
	}
	if rows[0].PolicyDir != "/policies/a" || rows[1].PolicyDir != "/policies/b" {
		t.Fatalf("order = %q, %q", rows[0].PolicyDir, rows[1].PolicyDir)
	}
	if len(rows[0].Users) != 2 || rows[0].Users[0] != "alice" {
		t.Fatalf("users were not copied: %+v", rows[0].Users)
	}
}

func TestBeginSessionRequiresIdentityAndRejectsDuplicate(t *testing.T) {
	p := impl.NewInstancePolicy()
	if _, err := p.BeginSession(impl.SessionInfo{ID: "s1"}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("missing user: want ErrInvalidInput, got %v", err)
	}
	if _, err := p.BeginSession(impl.SessionInfo{User: "alice"}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("missing id: want ErrInvalidInput, got %v", err)
	}
	if _, err := p.BeginSession(testSession("s1", "alice")); err != nil {
		t.Fatalf("begin session: %v", err)
	}
	if _, err := p.BeginSession(testSession("s1", "alice")); !errors.Is(err, impl.ErrDuplicateSession) {
		t.Fatalf("duplicate session: want ErrDuplicateSession, got %v", err)
	}
}

func TestPlanUserMethodBuildsPrivatePath(t *testing.T) {
	p := mustInstancePolicy(t, impl.PolicyRow{
		PolicyDir:      "/policies/home",
		InstancePrefix: "~/.pam-private/%u",
		Method:         "user",
	})
	plan, err := p.BeginSession(testSession("s1", "alice"))
	if err != nil {
		t.Fatalf("begin session: %v", err)
	}
	if len(plan.Skips) != 0 {
		t.Fatalf("skips = %+v, want none", plan.Skips)
	}
	if len(plan.Mounts) != 1 {
		t.Fatalf("mounts = %d, want 1", len(plan.Mounts))
	}
	m := plan.Mounts[0]
	if m.MountID != "/policies/home|user.alice" {
		t.Fatalf("mount id = %q", m.MountID)
	}
	if m.InstanceName != "user.alice" || m.Key != "alice" || m.Method != "user" {
		t.Fatalf("instance = %+v", m)
	}
	if m.PrivatePath != "/home/alice/.pam-private/alice/user.alice" {
		t.Fatalf("private path = %q", m.PrivatePath)
	}
	if m.TargetPath != "/policies/home" || m.PolicyDir != "/policies/home" {
		t.Fatalf("target = %+v", m)
	}
	if plan.SessionID != "s1" {
		t.Fatalf("session id = %q", plan.SessionID)
	}
}

func TestPlanExpandsPercentUWithoutTilde(t *testing.T) {
	p := mustInstancePolicy(t, impl.PolicyRow{
		PolicyDir:      "/policies/scratch",
		InstancePrefix: "/var/inst/%u/",
		Method:         "user",
		Users:          []string{"alice"},
	})
	plan, err := p.BeginSession(testSession("s2", "alice"))
	if err != nil {
		t.Fatalf("begin session: %v", err)
	}
	if len(plan.Mounts) != 1 {
		t.Fatalf("mounts = %d, want 1", len(plan.Mounts))
	}
	if got := plan.Mounts[0].PrivatePath; got != "/var/inst/alice/user.alice" {
		t.Fatalf("private path = %q", got)
	}
}

func TestPlanInclusionListSkipsOtherUser(t *testing.T) {
	p := mustInstancePolicy(t, impl.PolicyRow{
		PolicyDir:      "/policies/home",
		InstancePrefix: "/srv/%u",
		Method:         "user",
		Users:          []string{"bob"},
	})
	plan, err := p.BeginSession(testSession("s3", "alice"))
	if err != nil {
		t.Fatalf("begin session: %v", err)
	}
	if len(plan.Mounts) != 0 {
		t.Fatalf("mounts = %+v, want none", plan.Mounts)
	}
	if len(plan.Skips) != 1 || plan.Skips[0].Reason != "NotListed" {
		t.Fatalf("skips = %+v, want one NotListed", plan.Skips)
	}
	if plan.Skips[0].PolicyDir != "/policies/home" {
		t.Fatalf("skip policy dir = %q", plan.Skips[0].PolicyDir)
	}
}

func TestPlanEmptyUserListAppliesToEveryone(t *testing.T) {
	p := mustInstancePolicy(t, impl.PolicyRow{
		PolicyDir:      "/policies/home",
		InstancePrefix: "/srv/%u",
		Method:         "user",
	})
	plan, err := p.BeginSession(testSession("s4", "carol"))
	if err != nil {
		t.Fatalf("begin session: %v", err)
	}
	if len(plan.Skips) != 0 {
		t.Fatalf("skips = %+v, want none", plan.Skips)
	}
	if len(plan.Mounts) != 1 || plan.Mounts[0].InstanceName != "user.carol" {
		t.Fatalf("mounts = %+v", plan.Mounts)
	}
}

func TestPlanDuplicatePolicyDirSingleInstance(t *testing.T) {
	p := mustInstancePolicy(t,
		impl.PolicyRow{PolicyDir: "/policies/shared", InstancePrefix: "/srv/%u", Method: "user"},
		impl.PolicyRow{PolicyDir: "/policies/shared", InstancePrefix: "/srv/%u", Method: "level"},
	)
	sess := testSession("s5", "alice")
	sess.Level = "staff"
	plan, err := p.BeginSession(sess)
	if err != nil {
		t.Fatalf("begin session: %v", err)
	}
	if len(plan.Mounts) != 1 {
		t.Fatalf("mounts = %d, want 1", len(plan.Mounts))
	}
	if plan.Mounts[0].InstanceName != "user.alice" {
		t.Fatalf("instance = %q, want first row's user instance", plan.Mounts[0].InstanceName)
	}
	if len(plan.Skips) != 1 || plan.Skips[0].Reason != "DuplicatePolicy" {
		t.Fatalf("skips = %+v, want one DuplicatePolicy", plan.Skips)
	}
}

func TestPlanLevelMethodUsesLevel(t *testing.T) {
	p := mustInstancePolicy(t, impl.PolicyRow{
		PolicyDir:      "/policies/level",
		InstancePrefix: "/srv/%u",
		Method:         "level",
	})
	sess := testSession("s6", "alice")
	sess.Level = "confidential"
	plan, err := p.BeginSession(sess)
	if err != nil {
		t.Fatalf("begin session: %v", err)
	}
	if len(plan.Mounts) != 1 {
		t.Fatalf("mounts = %d, want 1", len(plan.Mounts))
	}
	m := plan.Mounts[0]
	if m.InstanceName != "level.confidential" || m.Key != "confidential" || m.Method != "level" {
		t.Fatalf("mount = %+v", m)
	}
}

func TestPlanContextMethodUsesContext(t *testing.T) {
	p := mustInstancePolicy(t, impl.PolicyRow{
		PolicyDir:      "/policies/context",
		InstancePrefix: "/srv/%u",
		Method:         "context",
	})
	sess := testSession("s7", "alice")
	sess.Context = "spaces"
	plan, err := p.BeginSession(sess)
	if err != nil {
		t.Fatalf("begin session: %v", err)
	}
	if len(plan.Mounts) != 1 {
		t.Fatalf("mounts = %d, want 1", len(plan.Mounts))
	}
	if got := plan.Mounts[0].InstanceName; got != "context.spaces" {
		t.Fatalf("instance = %q", got)
	}
}

func TestBeginSessionPlanQuery(t *testing.T) {
	p := impl.NewInstancePolicy()
	if _, err := p.BeginSession(testSession("s8", "alice")); err != nil {
		t.Fatalf("begin session: %v", err)
	}
	plan, ok := p.Plan("s8")
	if !ok {
		t.Fatal("plan for s8 should exist")
	}
	if plan.SessionID != "s8" || len(plan.Mounts) != 0 || len(plan.Skips) != 0 {
		t.Fatalf("plan = %+v", plan)
	}
	if _, ok := p.Plan("missing"); ok {
		t.Fatal("plan for missing session should not exist")
	}
}

func TestEndSessionReclaimsOwnMounts(t *testing.T) {
	p := mustInstancePolicy(t, impl.PolicyRow{
		PolicyDir:      "/policies/home",
		InstancePrefix: "/srv/%u",
		Method:         "user",
	})
	plan, err := p.BeginSession(testSession("s9", "alice"))
	if err != nil {
		t.Fatalf("begin session: %v", err)
	}
	mountID := plan.Mounts[0].MountID
	if err := p.Register("s9", mountID); err != nil {
		t.Fatalf("register: %v", err)
	}
	if !p.Mounted(mountID) {
		t.Fatal("mount should be held before session end")
	}
	report, err := p.EndSession("s9")
	if err != nil {
		t.Fatalf("end session: %v", err)
	}
	if len(report.Reclaimed) != 1 || report.Reclaimed[0].MountID != mountID {
		t.Fatalf("reclaimed = %+v", report.Reclaimed)
	}
	if p.Mounted(mountID) {
		t.Fatal("mount should be released after session end")
	}
	if got := len(p.Mounts("s9")); got != 0 {
		t.Fatalf("mounts after end = %d, want 0", got)
	}
	if _, ok := p.Plan("s9"); ok {
		t.Fatal("plan should be gone after session end")
	}
	if got := p.Stats().Reclaimed; got != 1 {
		t.Fatalf("reclaimed count = %d, want 1", got)
	}
}

func TestRegisterRejectsUnknownMountAndIsIdempotent(t *testing.T) {
	p := mustInstancePolicy(t, impl.PolicyRow{
		PolicyDir:      "/policies/home",
		InstancePrefix: "/srv/%u",
		Method:         "user",
	})
	if err := p.Register("missing", "x"); !errors.Is(err, impl.ErrUnknownSession) {
		t.Fatalf("unknown session: want ErrUnknownSession, got %v", err)
	}
	plan, err := p.BeginSession(testSession("s10", "alice"))
	if err != nil {
		t.Fatalf("begin session: %v", err)
	}
	if err := p.Register("s10", "bogus"); !errors.Is(err, impl.ErrUnknownMount) {
		t.Fatalf("unknown mount: want ErrUnknownMount, got %v", err)
	}
	mountID := plan.Mounts[0].MountID
	if err := p.Register("s10", mountID); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := p.Register("s10", mountID); err != nil {
		t.Fatalf("register again: %v", err)
	}
	if got := len(p.Mounts("s10")); got != 1 {
		t.Fatalf("mounts = %d, want 1", got)
	}
	if got := p.Stats().Mounted; got != 1 {
		t.Fatalf("mounted count = %d, want 1", got)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	p := mustInstancePolicy(t,
		impl.PolicyRow{PolicyDir: "/policies/a", InstancePrefix: "/srv/%u", Method: "user"},
		impl.PolicyRow{PolicyDir: "/policies/b", InstancePrefix: "/srv/%u", Method: "user", Users: []string{"alice"}},
	)
	plan, err := p.BeginSession(testSession("s11", "alice"))
	if err != nil {
		t.Fatalf("begin session: %v", err)
	}
	if len(plan.Mounts) != 2 {
		t.Fatalf("mounts = %d, want 2", len(plan.Mounts))
	}
	mountID := plan.Mounts[0].MountID
	if err := p.Register("s11", mountID); err != nil {
		t.Fatalf("register: %v", err)
	}
	snap := p.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snap.Version)
	}
	restored := impl.NewInstancePolicy()
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := len(restored.Policies()); got != 2 {
		t.Fatalf("restored policies = %d, want 2", got)
	}
	restoredPlan, ok := restored.Plan("s11")
	if !ok || len(restoredPlan.Mounts) != 2 {
		t.Fatalf("restored plan = %+v, ok=%v", restoredPlan, ok)
	}
	if !restored.Mounted(mountID) {
		t.Fatal("restored mount should be held")
	}
	if got := len(restored.Mounts("s11")); got != 1 {
		t.Fatalf("restored mounts = %d, want 1", got)
	}
	if got := restored.Stats().Mounted; got != 1 {
		t.Fatalf("restored mounted count = %d, want 1", got)
	}
}

func TestRestoreRejectsBadSnapshot(t *testing.T) {
	p := impl.NewInstancePolicy()
	if err := p.Restore(impl.PolicySnapshot{Version: 9}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("version 9: want ErrInvalidInput, got %v", err)
	}
	if err := p.Restore(impl.PolicySnapshot{}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("version 0: want ErrInvalidInput, got %v", err)
	}
	if got := len(p.Policies()); got != 0 {
		t.Fatalf("policies after failed restore = %d, want 0", got)
	}
}
