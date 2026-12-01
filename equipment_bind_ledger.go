package task

import (
	"errors"
	"sync"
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
	errNotImplemented = errors.New("not implemented")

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

// Register 登记一件装备。
func (l *BindLedger) Register(spec ItemSpec) error {
	return errNotImplemented
}

// BindOnPickup 处理拾取事件。
func (l *BindLedger) BindOnPickup(itemID string) error {
	return errNotImplemented
}

// Equip 穿戴装备。
func (l *BindLedger) Equip(itemID string) error {
	return errNotImplemented
}

// Unequip 卸下装备。
func (l *BindLedger) Unequip(itemID string) error {
	return errNotImplemented
}

// MarkUsed 处理使用事件。
func (l *BindLedger) MarkUsed(itemID string) error {
	return errNotImplemented
}

// BindType 返回当前绑定类型。
func (l *BindLedger) BindType(itemID string) (string, error) {
	return "", errNotImplemented
}

// CanTrade 返回物品是否可以走交易。
func (l *BindLedger) CanTrade(itemID string) (bool, error) {
	return false, errNotImplemented
}

// Transfer 做账号内角色间转移。
func (l *BindLedger) Transfer(itemID, toAccount, toCharacter string) error {
	return errNotImplemented
}

// Trade 走一次跨账号交易。
func (l *BindLedger) Trade(itemID, toAccount string) error {
	return errNotImplemented
}

// Audit 返回绑定审计视图。
func (l *BindLedger) Audit(itemID string) (BindAudit, error) {
	return BindAudit{}, errNotImplemented
}

// Snapshot 输出一份绑定台账快照。
func (l *BindLedger) Snapshot() BindSnapshot {
	return BindSnapshot{}
}

// Restore 用快照替换整份台账。
func (l *BindLedger) Restore(snap BindSnapshot) error {
	return errNotImplemented
}
