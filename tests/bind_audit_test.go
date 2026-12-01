package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-game-12"
)

// 片段一：一次穿戴失败前后的绑定类型对照。
// 等级不足导致穿戴失败，绑定类型与事件链必须原样保留。
func TestAuditEquipFailureKeepsBindType(t *testing.T) {
	l := impl.NewBindLedger()
	spec := chestSpec("plate-1")
	spec.Level = 10
	registerItem(t, l, spec)

	before, err := l.Audit("plate-1")
	if err != nil {
		t.Fatalf("audit before: %v", err)
	}
	if before.BindType != impl.BindNone || before.BoundAt != 0 || len(before.Events) != 0 {
		t.Fatalf("before failed equip: %+v", before)
	}

	if err := l.Equip("plate-1"); !errors.Is(err, impl.ErrLevelTooLow) {
		t.Fatalf("want ErrLevelTooLow, got %v", err)
	}

	after, err := l.Audit("plate-1")
	if err != nil {
		t.Fatalf("audit after: %v", err)
	}
	if after.BindType != before.BindType || after.BoundAt != before.BoundAt ||
		len(after.Events) != len(before.Events) || after.Equipped {
		t.Fatalf("failed equip must not change binding: before=%+v after=%+v", before, after)
	}
	tradable, err := l.CanTrade("plate-1")
	if err != nil || !tradable {
		t.Fatalf("failed equip must leave item tradable, got %v err=%v", tradable, err)
	}
}

// 片段二：一件装备脱下后仍被交易行拒绝的判定。
// 穿戴已把绑定推进到 equip，卸下只清除装备标记，不解除绑定。
func TestAuditUnequippedStillRejected(t *testing.T) {
	l := impl.NewBindLedger()
	registerItem(t, l, chestSpec("plate-1"))

	if err := l.Equip("plate-1"); err != nil {
		t.Fatalf("equip: %v", err)
	}
	if err := l.Unequip("plate-1"); err != nil {
		t.Fatalf("unequip: %v", err)
	}

	audit, err := l.Audit("plate-1")
	if err != nil {
		t.Fatalf("audit: %v", err)
	}
	if audit.BindType != impl.BindEquip || audit.Equipped {
		t.Fatalf("unequip keeps binding: %+v", audit)
	}
	tradable, err := l.CanTrade("plate-1")
	if err != nil || tradable {
		t.Fatalf("unequipped bound item must not be tradable, got %v err=%v", tradable, err)
	}
	if err := l.Trade("plate-1", "acct-2"); !errors.Is(err, impl.ErrNotTradeable) {
		t.Fatalf("want ErrNotTradeable, got %v", err)
	}
	audit, err = l.Audit("plate-1")
	if err != nil || audit.AccountID != "acct-1" || audit.BindType != impl.BindEquip {
		t.Fatalf("rejected trade must not move ownership: %+v err=%v", audit, err)
	}
}

// 片段三：同一件账号绑定装备在账号内转移与跨账号尝试上的两种结论。
func TestAuditAccountBoundTransferVsCrossAccount(t *testing.T) {
	l := impl.NewBindLedger()
	spec := chestSpec("plate-1")
	spec.AccountBound = true
	registerItem(t, l, spec)

	audit, err := l.Audit("plate-1")
	if err != nil {
		t.Fatalf("audit: %v", err)
	}
	if audit.BindType != impl.BindAccount || audit.BoundAt <= 0 || len(audit.Events) != 1 {
		t.Fatalf("account bound at register: %+v", audit)
	}
	tradable, err := l.CanTrade("plate-1")
	if err != nil || tradable {
		t.Fatalf("account bound item must never be tradable, got %v err=%v", tradable, err)
	}

	if err := l.Transfer("plate-1", "acct-1", "char-2"); err != nil {
		t.Fatalf("transfer within account: %v", err)
	}
	audit, err = l.Audit("plate-1")
	if err != nil || audit.Owner != "char-2" || audit.BindType != impl.BindAccount {
		t.Fatalf("after in-account transfer: %+v err=%v", audit, err)
	}

	if err := l.Transfer("plate-1", "acct-2", "char-9"); !errors.Is(err, impl.ErrCrossAccount) {
		t.Fatalf("want ErrCrossAccount, got %v", err)
	}
	if err := l.Trade("plate-1", "acct-2"); !errors.Is(err, impl.ErrNotTradeable) {
		t.Fatalf("want ErrNotTradeable, got %v", err)
	}
	audit, err = l.Audit("plate-1")
	if err != nil || audit.Owner != "char-2" || audit.AccountID != "acct-1" {
		t.Fatalf("rejected cross-account moves must not change ownership: %+v err=%v", audit, err)
	}
}
