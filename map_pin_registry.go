package task

import (
	"errors"
	"sync"
	"time"
)

// 图钉的归属类型。
type PinKind string

const (
	// PinPersonal 表示只有创建者本人可见的个人图钉。
	PinPersonal PinKind = "personal"
	// PinShared 表示全队可见、按创建时刻过期的共享图钉。
	PinShared PinKind = "shared"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示图钉或队伍参数不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrUnknownPin 表示图钉没有登记。
	ErrUnknownPin = errors.New("unknown pin")
	// ErrDuplicatePin 表示图钉标识已经存在。
	ErrDuplicatePin = errors.New("pin exists")
	// ErrUnknownTeam 表示队伍没有登记。
	ErrUnknownTeam = errors.New("unknown team")
	// ErrDuplicateTeam 表示队伍已经登记过。
	ErrDuplicateTeam = errors.New("team exists")
	// ErrPersonalLimit 表示个人图钉达到上限。
	ErrPersonalLimit = errors.New("personal pin limit")
	// ErrSharedLimit 表示共享图钉达到上限。
	ErrSharedLimit = errors.New("shared pin limit")
	// ErrNoPermission 表示当前玩家没有删除权限。
	ErrNoPermission = errors.New("no permission")
	// ErrAlreadyShared 表示图钉已经是共享状态。
	ErrAlreadyShared = errors.New("already shared")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// PinConfig 是图钉登记的分池上限与共享过期时间。
type PinConfig struct {
	PersonalLimit int
	SharedLimit   int
	SharedTTL     time.Duration
}

// PinSpec 是一枚待放置图钉的描述。
type PinSpec struct {
	PinID     string
	PlayerID  string
	TeamID    string
	Label     string
	Kind      PinKind
	CreatedAt time.Time
}

// Pin 是一枚已经登记的图钉。
type Pin struct {
	PinID     string
	PlayerID  string
	TeamID    string
	Label     string
	Kind      PinKind
	CreatedAt time.Time
}

// PinCount 是某个玩家两个池子的占用数量。
type PinCount struct {
	Personal int
	Shared   int
}

// TeamState 是快照里的一支队伍。
type TeamState struct {
	TeamID    string
	CaptainID string
}

// PinSnapshot 是一份图钉登记快照。
type PinSnapshot struct {
	Version int
	Teams   []TeamState
	Pins    []Pin
}

// PinRegistry 维护个人图钉池与队伍共享图钉池。
type PinRegistry struct {
	mu    sync.Mutex
	cfg   PinConfig
	teams map[string]string
	pins  map[string]Pin
}

// NewPinRegistry 建立一份空登记表。
func NewPinRegistry(cfg PinConfig) (*PinRegistry, error) {
	return nil, errNotImplemented
}

// RegisterTeam 登记一支队伍与它的队长。
func (r *PinRegistry) RegisterTeam(teamID, captainID string) error {
	return errNotImplemented
}

// Place 放置一枚图钉。
func (r *PinRegistry) Place(spec PinSpec) error {
	return errNotImplemented
}

// Delete 删除一枚图钉。
func (r *PinRegistry) Delete(pinID, playerID string) error {
	return errNotImplemented
}

// Visible 返回某玩家在指定队伍地图上此刻可见的图钉。
func (r *PinRegistry) Visible(teamID, playerID string, now time.Time) ([]Pin, error) {
	return nil, errNotImplemented
}

// Share 把个人图钉转成共享图钉。
func (r *PinRegistry) Share(pinID, playerID string) error {
	return errNotImplemented
}

// Sweep 清理已经过期的共享图钉。
func (r *PinRegistry) Sweep(now time.Time) int {
	return 0
}

// Get 返回一枚图钉。
func (r *PinRegistry) Get(pinID string) (Pin, bool) {
	return Pin{}, false
}

// Count 返回某玩家两个池子的占用数量。
func (r *PinRegistry) Count(playerID string) PinCount {
	return PinCount{}
}

// Snapshot 输出一份图钉登记快照。
func (r *PinRegistry) Snapshot() PinSnapshot {
	return PinSnapshot{}
}

// Restore 用快照替换整份登记表。
func (r *PinRegistry) Restore(snap PinSnapshot) error {
	return errNotImplemented
}
