package task

import (
	"errors"
	"sort"
	"sync"
	"time"
)

// 装备的绑定类型。
const (
	BindNone    = "none"
	BindPickup  = "pickup"
	BindEquip   = "equip"
	BindUse     = "use"
	BindAccount = "account"
)

var (
	// ErrInvalidInput 表示物品标识或参数不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrDuplicateItem 表示物品已经登记过。
	ErrDuplicateItem = errors.New("item exists")
	// ErrUnknownItem 表示物品没有登记。
	ErrUnknownItem = errors.New("unknown item")
	// ErrLevelTooLow 表示角色等级不足。
	ErrLevelTooLow = errors.New("level too low")
	// ErrSlotConflict 表示同槽位已经有装备。
	ErrSlotConflict = errors.New("slot conflict")
	// ErrAlreadyEquipped 表示物品已经在装备栏里。
	ErrAlreadyEquipped = errors.New("already equipped")
	// ErrNotEquipped 表示物品当前没有装备。
	ErrNotEquipped = errors.New("not equipped")
	// ErrNotTradeable 表示已绑定物品不允许交易。
	ErrNotTradeable = errors.New("not tradeable")
	// ErrNotTransferable 表示物品不是账号绑定，不能做账号内转移。
	ErrNotTransferable = errors.New("not transferable")
	// ErrCrossAccount 表示转移目标不属于同一账号。
	ErrCrossAccount = errors.New("cross account")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// ItemSpec 是一件装备的登记信息。
type ItemSpec struct {
	ItemID        string
	AccountID     string
	CharacterID   string
	Level         int
	LevelRequired int
	Slot          string
	// AccountBound 为真时，登记即进入账号绑定。
	AccountBound bool
}

// BindEvent 是一条绑定事件。
type BindEvent struct {
	Kind     string
	BindType string
	Seq      int64
}

// BindAudit 是一件装备的绑定审计视图。
type BindAudit struct {
	ItemID    string
	AccountID string
	Owner     string
	BindType  string
	BoundAt   int64
	Equipped  bool
	Events    []BindEvent
}

// ItemState 是快照里单件装备的状态。
type ItemState struct {
	ItemID        string
	AccountID     string
	CharacterID   string
	Level         int
	LevelRequired int
	Slot          string
	BindType      string
	BoundAt       int64
	Equipped      bool
	Owner         string
	Events        []BindEvent
}

// BindSnapshot 是一份绑定台账快照。
type BindSnapshot struct {
	Version int
	Items   []ItemState
}

type bindItem struct {
	spec     ItemSpec
	bindType string
	boundAt  int64
	equipped bool
	owner    string
	events   []BindEvent
}

// BindLedger 维护每件装备的绑定类型、归属与绑定事件。
type BindLedger struct {
	mu    sync.Mutex
	items map[string]*bindItem
	seq   int64
}

// NewBindLedger 建立一份空台账。
func NewBindLedger() *BindLedger {
	return &BindLedger{items: make(map[string]*bindItem)}
}

func nowUnix() int64 {
	return time.Now().Unix()
}

// nextEvent 生成下一条绑定事件，序号在台账内单调递增。
// 调用方必须持有 l.mu。
func (l *BindLedger) nextEvent(kind, bindType string) BindEvent {
	l.seq++
	return BindEvent{Kind: kind, BindType: bindType, Seq: l.seq}
}

// bind 把物品从 none 推进到目标绑定类型，并记下绑定时刻与事件。
// 已经绑定的物品保持原类型，不降级也不覆盖。
// 调用方必须持有 l.mu。
func (l *BindLedger) bind(item *bindItem, kind, bindType string) {
	if item.bindType != BindNone {
		return
	}
	item.bindType = bindType
	item.boundAt = nowUnix()
	item.events = append(item.events, l.nextEvent(kind, bindType))
}

// Register 登记一件装备。
func (l *BindLedger) Register(spec ItemSpec) error {
	if spec.ItemID == "" || spec.AccountID == "" || spec.CharacterID == "" || spec.Slot == "" ||
		spec.Level < 0 || spec.LevelRequired < 0 {
		return ErrInvalidInput
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.items[spec.ItemID]; ok {
		return ErrDuplicateItem
	}
	item := &bindItem{
		spec:     spec,
		bindType: BindNone,
		owner:    spec.CharacterID,
	}
	if spec.AccountBound {
		l.bind(item, "register", BindAccount)
	}
	l.items[spec.ItemID] = item
	return nil
}

// BindOnPickup 处理拾取事件。
func (l *BindLedger) BindOnPickup(itemID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	item, ok := l.items[itemID]
	if !ok {
		return ErrUnknownItem
	}
	l.bind(item, "pickup", BindPickup)
	return nil
}

// Equip 穿戴装备。
func (l *BindLedger) Equip(itemID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	item, ok := l.items[itemID]
	if !ok {
		return ErrUnknownItem
	}
	if item.equipped {
		return ErrAlreadyEquipped
	}
	if item.spec.Level < item.spec.LevelRequired {
		return ErrLevelTooLow
	}
	for _, other := range l.items {
		if other != item && other.equipped && other.owner == item.owner &&
			other.spec.Slot == item.spec.Slot {
			return ErrSlotConflict
		}
	}
	item.equipped = true
	l.bind(item, "equip", BindEquip)
	return nil
}

// Unequip 卸下装备。
func (l *BindLedger) Unequip(itemID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	item, ok := l.items[itemID]
	if !ok {
		return ErrUnknownItem
	}
	if !item.equipped {
		return ErrNotEquipped
	}
	item.equipped = false
	return nil
}

// MarkUsed 处理使用事件。
func (l *BindLedger) MarkUsed(itemID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	item, ok := l.items[itemID]
	if !ok {
		return ErrUnknownItem
	}
	l.bind(item, "use", BindUse)
	return nil
}

// BindType 返回当前绑定类型。
func (l *BindLedger) BindType(itemID string) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	item, ok := l.items[itemID]
	if !ok {
		return "", ErrUnknownItem
	}
	return item.bindType, nil
}

// CanTrade 返回物品是否可以走交易。
func (l *BindLedger) CanTrade(itemID string) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	item, ok := l.items[itemID]
	if !ok {
		return false, ErrUnknownItem
	}
	return item.bindType == BindNone, nil
}

// Transfer 做账号内角色间转移。
func (l *BindLedger) Transfer(itemID, toAccount, toCharacter string) error {
	if itemID == "" || toAccount == "" || toCharacter == "" {
		return ErrInvalidInput
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	item, ok := l.items[itemID]
	if !ok {
		return ErrUnknownItem
	}
	if item.bindType != BindAccount {
		return ErrNotTransferable
	}
	if toAccount != item.spec.AccountID {
		return ErrCrossAccount
	}
	item.owner = toCharacter
	return nil
}

// Trade 走一次跨账号交易。
func (l *BindLedger) Trade(itemID, toAccount string) error {
	if itemID == "" || toAccount == "" {
		return ErrInvalidInput
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	item, ok := l.items[itemID]
	if !ok {
		return ErrUnknownItem
	}
	if item.bindType != BindNone {
		return ErrNotTradeable
	}
	item.spec.AccountID = toAccount
	item.owner = toAccount
	return nil
}

// Audit 返回绑定审计视图。
func (l *BindLedger) Audit(itemID string) (BindAudit, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	item, ok := l.items[itemID]
	if !ok {
		return BindAudit{}, ErrUnknownItem
	}
	audit := BindAudit{
		ItemID:    item.spec.ItemID,
		AccountID: item.spec.AccountID,
		Owner:     item.owner,
		BindType:  item.bindType,
		BoundAt:   item.boundAt,
		Equipped:  item.equipped,
	}
	if len(item.events) > 0 {
		audit.Events = append([]BindEvent(nil), item.events...)
	}
	return audit, nil
}

// Snapshot 输出一份绑定台账快照。
func (l *BindLedger) Snapshot() BindSnapshot {
	l.mu.Lock()
	defer l.mu.Unlock()
	snap := BindSnapshot{Version: 1}
	ids := make([]string, 0, len(l.items))
	for id := range l.items {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		item := l.items[id]
		state := ItemState{
			ItemID:        item.spec.ItemID,
			AccountID:     item.spec.AccountID,
			CharacterID:   item.spec.CharacterID,
			Level:         item.spec.Level,
			LevelRequired: item.spec.LevelRequired,
			Slot:          item.spec.Slot,
			BindType:      item.bindType,
			BoundAt:       item.boundAt,
			Equipped:      item.equipped,
			Owner:         item.owner,
		}
		if len(item.events) > 0 {
			state.Events = append([]BindEvent(nil), item.events...)
		}
		snap.Items = append(snap.Items, state)
	}
	return snap
}

func validBindType(bindType string) bool {
	switch bindType {
	case BindNone, BindPickup, BindEquip, BindUse, BindAccount:
		return true
	}
	return false
}

// Restore 用快照替换整份台账。
func (l *BindLedger) Restore(snap BindSnapshot) error {
	if snap.Version != 1 {
		return ErrInvalidSnapshot
	}
	items := make(map[string]*bindItem, len(snap.Items))
	var maxSeq int64
	for _, state := range snap.Items {
		if state.ItemID == "" || state.AccountID == "" || state.CharacterID == "" ||
			state.Slot == "" || state.Owner == "" {
			return ErrInvalidSnapshot
		}
		if state.Level < 0 || state.LevelRequired < 0 {
			return ErrInvalidSnapshot
		}
		if !validBindType(state.BindType) {
			return ErrInvalidSnapshot
		}
		if state.BindType == BindNone && state.BoundAt != 0 {
			return ErrInvalidSnapshot
		}
		if _, ok := items[state.ItemID]; ok {
			return ErrInvalidSnapshot
		}
		events := append([]BindEvent(nil), state.Events...)
		for _, ev := range events {
			if ev.Seq > maxSeq {
				maxSeq = ev.Seq
			}
		}
		items[state.ItemID] = &bindItem{
			spec: ItemSpec{
				ItemID:        state.ItemID,
				AccountID:     state.AccountID,
				CharacterID:   state.CharacterID,
				Level:         state.Level,
				LevelRequired: state.LevelRequired,
				Slot:          state.Slot,
				AccountBound:  state.BindType == BindAccount,
			},
			bindType: state.BindType,
			boundAt:  state.BoundAt,
			equipped: state.Equipped,
			owner:    state.Owner,
			events:   events,
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.items = items
	l.seq = maxSeq
	return nil
}
