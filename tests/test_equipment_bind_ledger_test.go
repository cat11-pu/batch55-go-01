package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-game-12"
)

func chestSpec(id string) impl.ItemSpec {
	return impl.ItemSpec{
		ItemID:        id,
		AccountID:     "acct-1",
		CharacterID:   "char-1",
		Level:         80,
		LevelRequired: 60,
		Slot:          "chest",
	}
}

func registerItem(t *testing.T, l *impl.BindLedger, spec impl.ItemSpec) {
	t.Helper()
	if err := l.Register(spec); err != nil {
		t.Fatalf("register %s: %v", spec.ItemID, err)
	}
}

func TestRegisterAndDuplicateItem(t *testing.T) {
	l := impl.NewBindLedger()
	registerItem(t, l, chestSpec("plate-1"))
	if err := l.Register(chestSpec("plate-1")); !errors.Is(err, impl.ErrDuplicateItem) {
		t.Fatalf("want ErrDuplicateItem, got %v", err)
	}
	bindType, err := l.BindType("plate-1")
	if err != nil || bindType != impl.BindNone {
		t.Fatalf("fresh item: want none, got %q err=%v", bindType, err)
	}
	tradable, err := l.CanTrade("plate-1")
	if err != nil || !tradable {
		t.Fatalf("fresh item must be tradable, got %v err=%v", tradable, err)
	}
}

func TestRegisterRejectsInvalidSpec(t *testing.T) {
	l := impl.NewBindLedger()
	bad := []impl.ItemSpec{
		{ItemID: "", AccountID: "a", CharacterID: "c", Slot: "chest"},
		{ItemID: "x", AccountID: "", CharacterID: "c", Slot: "chest"},
		{ItemID: "y", AccountID: "a", CharacterID: "", Slot: "chest"},
		{ItemID: "z", AccountID: "a", CharacterID: "c", Slot: ""},
		{ItemID: "w", AccountID: "a", CharacterID: "c", Slot: "chest", Level: -1},
		{ItemID: "v", AccountID: "a", CharacterID: "c", Slot: "chest", LevelRequired: -1},
	}
	for _, spec := range bad {
		if err := l.Register(spec); !errors.Is(err, impl.ErrInvalidInput) {
			t.Fatalf("spec %+v: want ErrInvalidInput, got %v", spec, err)
		}
	}
}

func TestBindOnPickup(t *testing.T) {
	l := impl.NewBindLedger()
	registerItem(t, l, chestSpec("plate-1"))
	if err := l.BindOnPickup("plate-1"); err != nil {
		t.Fatalf("bind on pickup: %v", err)
	}
	bindType, err := l.BindType("plate-1")
	if err != nil || bindType != impl.BindPickup {
		t.Fatalf("want pickup, got %q err=%v", bindType, err)
	}
	tradable, err := l.CanTrade("plate-1")
	if err != nil || tradable {
		t.Fatalf("pickup bound item must not be tradable, got %v err=%v", tradable, err)
	}
}

func TestBindOnPickupKeepsExistingType(t *testing.T) {
	l := impl.NewBindLedger()
	registerItem(t, l, chestSpec("plate-1"))
	if err := l.Equip("plate-1"); err != nil {
		t.Fatalf("equip: %v", err)
	}
	if err := l.BindOnPickup("plate-1"); err != nil {
		t.Fatalf("bind on pickup: %v", err)
	}
	bindType, err := l.BindType("plate-1")
	if err != nil || bindType != impl.BindEquip {
		t.Fatalf("binding must not downgrade: want equip, got %q err=%v", bindType, err)
	}
}

func TestEquipLevelTooLow(t *testing.T) {
	l := impl.NewBindLedger()
	spec := chestSpec("plate-1")
	spec.Level = 10
	registerItem(t, l, spec)
	if err := l.Equip("plate-1"); !errors.Is(err, impl.ErrLevelTooLow) {
		t.Fatalf("want ErrLevelTooLow, got %v", err)
	}
}

func TestEquipSlotConflict(t *testing.T) {
	l := impl.NewBindLedger()
	registerItem(t, l, chestSpec("plate-1"))
	registerItem(t, l, chestSpec("plate-2"))
	if err := l.Equip("plate-1"); err != nil {
		t.Fatalf("equip first: %v", err)
	}
	if err := l.Equip("plate-2"); !errors.Is(err, impl.ErrSlotConflict) {
		t.Fatalf("want ErrSlotConflict, got %v", err)
	}
}

func TestUnequipFreesSlot(t *testing.T) {
	l := impl.NewBindLedger()
	registerItem(t, l, chestSpec("plate-1"))
	registerItem(t, l, chestSpec("plate-2"))
	if err := l.Equip("plate-1"); err != nil {
		t.Fatalf("equip first: %v", err)
	}
	if err := l.Unequip("plate-1"); err != nil {
		t.Fatalf("unequip: %v", err)
	}
	if err := l.Equip("plate-2"); err != nil {
		t.Fatalf("equip second after unequip: %v", err)
	}
	if err := l.Unequip("plate-2"); err != nil {
		t.Fatalf("unequip second: %v", err)
	}
	if err := l.Unequip("plate-2"); !errors.Is(err, impl.ErrNotEquipped) {
		t.Fatalf("double unequip: want ErrNotEquipped, got %v", err)
	}
}

func TestMarkUsedBinds(t *testing.T) {
	l := impl.NewBindLedger()
	registerItem(t, l, chestSpec("plate-1"))
	if err := l.MarkUsed("plate-1"); err != nil {
		t.Fatalf("mark used: %v", err)
	}
	if err := l.MarkUsed("plate-1"); err != nil {
		t.Fatalf("mark used twice: %v", err)
	}
	bindType, err := l.BindType("plate-1")
	if err != nil || bindType != impl.BindUse {
		t.Fatalf("want use, got %q err=%v", bindType, err)
	}
}

func TestUnknownItemErrors(t *testing.T) {
	l := impl.NewBindLedger()
	if _, err := l.BindType("ghost"); !errors.Is(err, impl.ErrUnknownItem) {
		t.Fatalf("bind type: want ErrUnknownItem, got %v", err)
	}
	if err := l.Equip("ghost"); !errors.Is(err, impl.ErrUnknownItem) {
		t.Fatalf("equip: want ErrUnknownItem, got %v", err)
	}
	if _, err := l.Audit("ghost"); !errors.Is(err, impl.ErrUnknownItem) {
		t.Fatalf("audit: want ErrUnknownItem, got %v", err)
	}
}

func TestTradeUnboundMovesAccount(t *testing.T) {
	l := impl.NewBindLedger()
	registerItem(t, l, chestSpec("plate-1"))
	if err := l.Trade("plate-1", "acct-2"); err != nil {
		t.Fatalf("trade: %v", err)
	}
	if err := l.Trade("plate-1", ""); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty target: want ErrInvalidInput, got %v", err)
	}
	audit, err := l.Audit("plate-1")
	if err != nil || audit.AccountID != "acct-2" {
		t.Fatalf("account after trade: %+v err=%v", audit, err)
	}
}

func TestTradeBoundItemRejected(t *testing.T) {
	l := impl.NewBindLedger()
	registerItem(t, l, chestSpec("plate-1"))
	if err := l.BindOnPickup("plate-1"); err != nil {
		t.Fatalf("bind on pickup: %v", err)
	}
	if err := l.Trade("plate-1", "acct-2"); !errors.Is(err, impl.ErrNotTradeable) {
		t.Fatalf("want ErrNotTradeable, got %v", err)
	}
}

func TestTransferSameAccountSucceeds(t *testing.T) {
	l := impl.NewBindLedger()
	spec := chestSpec("plate-1")
	spec.AccountBound = true
	registerItem(t, l, spec)
	if err := l.Transfer("plate-1", "acct-1", "char-2"); err != nil {
		t.Fatalf("transfer within account: %v", err)
	}
	audit, err := l.Audit("plate-1")
	if err != nil || audit.Owner != "char-2" {
		t.Fatalf("owner after transfer: %+v err=%v", audit, err)
	}
}

func TestTransferNonAccountBoundRejected(t *testing.T) {
	l := impl.NewBindLedger()
	registerItem(t, l, chestSpec("plate-1"))
	if err := l.BindOnPickup("plate-1"); err != nil {
		t.Fatalf("bind on pickup: %v", err)
	}
	if err := l.Transfer("plate-1", "acct-1", "char-2"); !errors.Is(err, impl.ErrNotTransferable) {
		t.Fatalf("want ErrNotTransferable, got %v", err)
	}
}

func TestAuditRecordsBindEvents(t *testing.T) {
	l := impl.NewBindLedger()
	registerItem(t, l, chestSpec("plate-1"))
	audit, err := l.Audit("plate-1")
	if err != nil {
		t.Fatalf("audit: %v", err)
	}
	if audit.BoundAt != 0 || len(audit.Events) != 0 {
		t.Fatalf("fresh item must have no bind: %+v", audit)
	}
	if err := l.BindOnPickup("plate-1"); err != nil {
		t.Fatalf("bind on pickup: %v", err)
	}
	audit, err = l.Audit("plate-1")
	if err != nil {
		t.Fatalf("audit: %v", err)
	}
	if audit.BoundAt <= 0 || len(audit.Events) != 1 || audit.Events[0].Kind != "pickup" {
		t.Fatalf("pickup event: %+v", audit)
	}
	registerItem(t, l, chestSpec("plate-2"))
	if err := l.Equip("plate-2"); err != nil {
		t.Fatalf("equip second: %v", err)
	}
	audit, err = l.Audit("plate-2")
	if err != nil || len(audit.Events) != 1 || audit.Events[0].Kind != "equip" {
		t.Fatalf("equip event: %+v err=%v", audit, err)
	}
}

func TestSnapshotRestore(t *testing.T) {
	l := impl.NewBindLedger()
	registerItem(t, l, chestSpec("plate-1"))
	if err := l.Equip("plate-1"); err != nil {
		t.Fatalf("equip: %v", err)
	}
	registerItem(t, l, chestSpec("plate-2"))
	snap := l.Snapshot()
	if snap.Version != 1 {
		t.Fatalf("version: want 1, got %d", snap.Version)
	}
	m := impl.NewBindLedger()
	if err := m.Restore(snap); err != nil {
		t.Fatalf("restore: %v", err)
	}
	bindType, err := m.BindType("plate-1")
	if err != nil || bindType != impl.BindEquip {
		t.Fatalf("restored bind: %q err=%v", bindType, err)
	}
	if err := m.Equip("plate-2"); !errors.Is(err, impl.ErrSlotConflict) {
		t.Fatalf("restored equipped state must hold the slot, got %v", err)
	}
	if err := m.Restore(impl.BindSnapshot{Version: 3}); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("bad version: want ErrInvalidSnapshot, got %v", err)
	}
	bad := impl.BindSnapshot{Version: 1, Items: []impl.ItemState{{ItemID: "x", AccountID: "a", CharacterID: "c", Slot: "chest", Level: -1, BindType: impl.BindNone, Owner: "c"}}}
	if err := m.Restore(bad); !errors.Is(err, impl.ErrInvalidSnapshot) {
		t.Fatalf("negative level: want ErrInvalidSnapshot, got %v", err)
	}
}
