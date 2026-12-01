package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-game-20"
)

func mustQuest(t *testing.T, f *impl.UnlockFrontier, id string, root impl.Predicate, grants ...string) {
	t.Helper()
	if err := f.AddQuest(id, root, grants); err != nil {
		t.Fatalf("add quest %s: %v", id, err)
	}
}

func factNode(id, fact string) impl.Predicate {
	return impl.Predicate{NodeID: id, Kind: impl.PredFact, Fact: fact}
}

func TestSetFactRejectsEmpty(t *testing.T) {
	f := impl.NewUnlockFrontier()
	if err := f.SetFact("", true); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
}

func TestSetFactAndFactsSorted(t *testing.T) {
	f := impl.NewUnlockFrontier()
	for _, name := range []string{"fact:b", "fact:a", "fact:c"} {
		if err := f.SetFact(name, true); err != nil {
			t.Fatalf("set %s: %v", name, err)
		}
	}
	if err := f.ClearFact("fact:c"); err != nil {
		t.Fatalf("clear: %v", err)
	}
	facts := f.Facts()
	if len(facts) != 2 || facts[0] != "fact:a" || facts[1] != "fact:b" {
		t.Fatalf("facts = %v, want [fact:a fact:b]", facts)
	}
}

func TestAddQuestRejectsDuplicate(t *testing.T) {
	f := impl.NewUnlockFrontier()
	mustQuest(t, f, "q1", factNode("root", "fact:a"))
	if err := f.AddQuest("q1", factNode("root", "fact:b"), nil); !errors.Is(err, impl.ErrDuplicateQuest) {
		t.Fatalf("want ErrDuplicateQuest, got %v", err)
	}
}

func TestAddQuestRejectsNotAboveNode(t *testing.T) {
	f := impl.NewUnlockFrontier()
	bad := impl.Predicate{
		NodeID: "root",
		Kind:   impl.PredNot,
		Children: []impl.Predicate{
			factNode("child", "fact:a"),
		},
	}
	if err := f.AddQuest("q1", bad, nil); !errors.Is(err, impl.ErrInvalidPredicate) {
		t.Fatalf("NOT over a child node: want ErrInvalidPredicate, got %v", err)
	}
	badRef := impl.Predicate{NodeID: "root", Kind: impl.PredNot, Ref: "child"}
	if err := f.AddQuest("q2", badRef, nil); !errors.Is(err, impl.ErrInvalidPredicate) {
		t.Fatalf("NOT over a ref: want ErrInvalidPredicate, got %v", err)
	}
}

func TestAddQuestRejectsUnknownRef(t *testing.T) {
	f := impl.NewUnlockFrontier()
	root := impl.Predicate{
		NodeID: "root",
		Kind:   impl.PredOr,
		Children: []impl.Predicate{
			factNode("a", "fact:a"),
			{NodeID: "b", Kind: impl.PredRef, Ref: "ghost"},
		},
	}
	if err := f.AddQuest("q1", root, nil); !errors.Is(err, impl.ErrUnknownRef) {
		t.Fatalf("want ErrUnknownRef, got %v", err)
	}
}

func TestAddQuestRejectsSelfReferenceCycle(t *testing.T) {
	f := impl.NewUnlockFrontier()
	root := impl.Predicate{
		NodeID: "root",
		Kind:   impl.PredOr,
		Children: []impl.Predicate{
			factNode("a", "fact:a"),
			{NodeID: "loop", Kind: impl.PredRef, Ref: "q9/loop"},
		},
	}
	err := f.AddQuest("q9", root, nil)
	if !errors.Is(err, impl.ErrCycle) {
		t.Fatalf("want ErrCycle, got %v", err)
	}
	var cycle *impl.CycleError
	if !errors.As(err, &cycle) {
		t.Fatalf("want CycleError, got %T", err)
	}
	if len(cycle.Path) != 2 || cycle.Path[0] != "q9/loop" || cycle.Path[1] != "q9/loop" {
		t.Fatalf("cycle path = %v, want [q9/loop q9/loop]", cycle.Path)
	}
}

func TestAddQuestRejectsUnknownQuestFact(t *testing.T) {
	f := impl.NewUnlockFrontier()
	root := impl.Predicate{
		NodeID: "root",
		Kind:   impl.PredAnd,
		Children: []impl.Predicate{
			factNode("a", "fact:a"),
			factNode("b", "quest:missing"),
		},
	}
	if err := f.AddQuest("q1", root, nil); !errors.Is(err, impl.ErrUnknownRef) {
		t.Fatalf("want ErrUnknownRef, got %v", err)
	}
}

func TestAdvanceUnlocksQuest(t *testing.T) {
	f := impl.NewUnlockFrontier()
	root := impl.Predicate{
		NodeID: "root",
		Kind:   impl.PredOr,
		Children: []impl.Predicate{
			factNode("n1", "fact:a"),
			factNode("n2", "fact:b"),
		},
	}
	mustQuest(t, f, "q1", root, "fact:d")
	if err := f.SetFact("fact:a", true); err != nil {
		t.Fatalf("set fact: %v", err)
	}
	report, err := f.Advance()
	if err != nil {
		t.Fatalf("advance: %v", err)
	}
	if report.Batch != 1 || len(report.Unlocked) != 1 || report.Unlocked[0] != "q1" {
		t.Fatalf("report = %+v, want batch 1 and q1 unlocked", report)
	}
	if len(report.Granted) != 1 || report.Granted[0] != "fact:d" {
		t.Fatalf("granted = %v, want [fact:d]", report.Granted)
	}
}

func TestCommitAppliesGrants(t *testing.T) {
	f := impl.NewUnlockFrontier()
	mustQuest(t, f, "q1", factNode("root", "fact:a"), "fact:d")
	if err := f.SetFact("fact:a", true); err != nil {
		t.Fatalf("set fact: %v", err)
	}
	if _, err := f.Advance(); err != nil {
		t.Fatalf("advance: %v", err)
	}
	if got := f.Commit(); got != 1 {
		t.Fatalf("commit = %d, want 1", got)
	}
	seen := false
	for _, name := range f.Facts() {
		if name == "fact:d" {
			seen = true
		}
	}
	if !seen {
		t.Fatalf("facts = %v, want fact:d applied", f.Facts())
	}
}

func TestAdvanceSortsAndDedupesGaps(t *testing.T) {
	f := impl.NewUnlockFrontier()
	root := impl.Predicate{
		NodeID: "root",
		Kind:   impl.PredAnd,
		Children: []impl.Predicate{
			factNode("n1", "fact:b"),
			factNode("n2", "fact:a"),
			factNode("n3", "fact:b"),
			factNode("n4", "fact:c"),
		},
	}
	mustQuest(t, f, "q1", root)
	report, err := f.Advance()
	if err != nil {
		t.Fatalf("advance: %v", err)
	}
	if len(report.Locked) != 1 || report.Locked[0].Quest != "q1" {
		t.Fatalf("locked = %+v, want q1", report.Locked)
	}
	gap := report.Locked[0].Gap
	if len(gap) != 3 || gap[0] != "fact:a" || gap[1] != "fact:b" || gap[2] != "fact:c" {
		t.Fatalf("gap = %v, want [fact:a fact:b fact:c]", gap)
	}
}

func TestRemoveQuest(t *testing.T) {
	f := impl.NewUnlockFrontier()
	mustQuest(t, f, "q1", factNode("root", "fact:a"))
	if f.QuestCount() != 1 {
		t.Fatalf("quest count = %d, want 1", f.QuestCount())
	}
	if err := f.RemoveQuest("q1"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if f.QuestCount() != 0 {
		t.Fatalf("quest count = %d, want 0", f.QuestCount())
	}
	if err := f.RemoveQuest("q1"); !errors.Is(err, impl.ErrUnknownQuest) {
		t.Fatalf("want ErrUnknownQuest, got %v", err)
	}
}

func TestGapsUnknownQuest(t *testing.T) {
	f := impl.NewUnlockFrontier()
	mustQuest(t, f, "q1", factNode("root", "fact:a"))
	gap, ok := f.Gaps("q1")
	if !ok || len(gap) != 1 || gap[0] != "fact:a" {
		t.Fatalf("gaps q1 = %v/%v, want [fact:a]", gap, ok)
	}
	if _, ok := f.Gaps("nope"); ok {
		t.Fatal("unknown quest should not report gaps")
	}
}

func TestSnapshotRestore(t *testing.T) {
	f := impl.NewUnlockFrontier()
	mustQuest(t, f, "q1", factNode("root", "fact:a"), "fact:d")
	if err := f.SetFact("fact:a", true); err != nil {
		t.Fatalf("set fact: %v", err)
	}
	if _, err := f.Advance(); err != nil {
		t.Fatalf("advance: %v", err)
	}
	snap := f.Snapshot()
	restored := impl.NewUnlockFrontier()
	if err := restored.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if restored.QuestCount() != 1 {
		t.Fatalf("quest count = %d, want 1", restored.QuestCount())
	}
	if len(restored.Facts()) != 1 || restored.Facts()[0] != "fact:a" {
		t.Fatalf("facts = %v, want [fact:a]", restored.Facts())
	}
	report := restored.Report()
	if report.Batch != 1 || len(report.Unlocked) != 1 || report.Unlocked[0] != "q1" {
		t.Fatalf("report = %+v, want restored batch 1", report)
	}
}

func TestRestoreRejectsVersion(t *testing.T) {
	f := impl.NewUnlockFrontier()
	if err := f.Restore(impl.FrontierState{Version: 9}); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("want ErrInvalidSnapshot, got %v", err)
	}
}

func TestStatsCounters(t *testing.T) {
	f := impl.NewUnlockFrontier()
	mustQuest(t, f, "q1", factNode("root", "fact:a"), "fact:d")
	if err := f.SetFact("fact:a", true); err != nil {
		t.Fatalf("set fact: %v", err)
	}
	if err := f.SetFact("fact:b", true); err != nil {
		t.Fatalf("set fact: %v", err)
	}
	if _, err := f.Advance(); err != nil {
		t.Fatalf("advance: %v", err)
	}
	stats := f.Stats()
	if stats.Quests != 1 || stats.Facts != 2 || stats.Batches != 1 || stats.Unlocked != 1 || stats.Pending != 1 {
		t.Fatalf("stats = %+v, want quests 1 facts 2 batches 1 unlocked 1 pending 1", stats)
	}
}
