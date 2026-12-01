package task

import (
	"errors"
	"sort"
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

// countPoolLocked 返回某玩家在指定类型池子中的已登记数量。
// 调用方必须持有 r.mu，保证图钉集合与计数来自同一时刻。
func (r *PinRegistry) countPoolLocked(playerID string, kind PinKind) int {
	count := 0
	for _, pin := range r.pins {
		if pin.PlayerID == playerID && pin.Kind == kind {
			count++
		}
	}
	return count
}

// expiredAt 返回共享图钉固定的过期时刻：创建时刻加上 SharedTTL，
// 查看、查询与转共享都不会重新计时。
func expiredAt(pin Pin, ttl time.Duration) time.Time {
	return pin.CreatedAt.Add(ttl)
}

// isExpired 判断图钉在 now 时刻是否已经到期或正好到期。
func isExpired(pin Pin, ttl time.Duration, now time.Time) bool {
	return !now.Before(expiredAt(pin, ttl))
}

// sortPins 按创建时刻升序排列，同一时刻按图钉标识升序排列。
func sortPins(pins []Pin) {
	sort.Slice(pins, func(i, j int) bool {
		left, right := pins[i], pins[j]
		if left.CreatedAt.Equal(right.CreatedAt) {
			return left.PinID < right.PinID
		}
		return left.CreatedAt.Before(right.CreatedAt)
	})
}

// snapshotVersion 是快照格式的固定版本。
const snapshotVersion = 1

// NewPinRegistry 建立一份空登记表。
func NewPinRegistry(cfg PinConfig) (*PinRegistry, error) {
	if cfg.PersonalLimit <= 0 || cfg.SharedLimit <= 0 || cfg.SharedTTL <= 0 {
		return nil, ErrInvalidInput
	}
	return &PinRegistry{
		cfg:   cfg,
		teams: make(map[string]string),
		pins:  make(map[string]Pin),
	}, nil
}

// RegisterTeam 登记一支队伍与它的队长。
func (r *PinRegistry) RegisterTeam(teamID, captainID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if teamID == "" || captainID == "" {
		return ErrInvalidInput
	}
	if _, exists := r.teams[teamID]; exists {
		return ErrDuplicateTeam
	}
	r.teams[teamID] = captainID
	return nil
}

// Place 放置一枚图钉。
func (r *PinRegistry) Place(spec PinSpec) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if spec.PinID == "" || spec.PlayerID == "" || spec.TeamID == "" {
		return ErrInvalidInput
	}
	if spec.Kind != PinPersonal && spec.Kind != PinShared {
		return ErrInvalidInput
	}
	if spec.CreatedAt.IsZero() {
		return ErrInvalidInput
	}
	if _, registered := r.teams[spec.TeamID]; !registered {
		return ErrUnknownTeam
	}
	if _, duplicated := r.pins[spec.PinID]; duplicated {
		return ErrDuplicatePin
	}

	switch spec.Kind {
	case PinPersonal:
		if r.countPoolLocked(spec.PlayerID, PinPersonal) >= r.cfg.PersonalLimit {
			return ErrPersonalLimit
		}
	case PinShared:
		if r.countPoolLocked(spec.PlayerID, PinShared) >= r.cfg.SharedLimit {
			return ErrSharedLimit
		}
	}

	r.pins[spec.PinID] = Pin{
		PinID:     spec.PinID,
		PlayerID:  spec.PlayerID,
		TeamID:    spec.TeamID,
		Label:     spec.Label,
		Kind:      spec.Kind,
		CreatedAt: spec.CreatedAt,
	}
	return nil
}

// Delete 删除一枚图钉。
func (r *PinRegistry) Delete(pinID, playerID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	pin, exists := r.pins[pinID]
	if !exists {
		return ErrUnknownPin
	}

	switch pin.Kind {
	case PinPersonal:
		if pin.PlayerID != playerID {
			return ErrNoPermission
		}
	case PinShared:
		captainID := r.teams[pin.TeamID]
		if pin.PlayerID != playerID && captainID != playerID {
			return ErrNoPermission
		}
	}

	delete(r.pins, pinID)
	return nil
}

// Visible 返回某玩家在指定队伍地图上此刻可见的图钉。
func (r *PinRegistry) Visible(teamID, playerID string, now time.Time) ([]Pin, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, registered := r.teams[teamID]; !registered {
		return nil, ErrUnknownTeam
	}

	visible := make([]Pin, 0)
	for _, pin := range r.pins {
		switch pin.Kind {
		case PinPersonal:
			// 个人图钉只属于创建者本人，不按队伍过滤。
			if pin.PlayerID == playerID {
				visible = append(visible, pin)
			}
		case PinShared:
			if pin.TeamID != teamID {
				continue
			}
			// 过期（含正好到期）的共享图钉不可见。
			if isExpired(pin, r.cfg.SharedTTL, now) {
				continue
			}
			visible = append(visible, pin)
		}
	}

	sortPins(visible)
	return visible, nil
}

// Share 把个人图钉转成共享图钉。
func (r *PinRegistry) Share(pinID, playerID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	pin, exists := r.pins[pinID]
	if !exists {
		return ErrUnknownPin
	}
	if pin.PlayerID != playerID {
		return ErrNoPermission
	}
	if pin.Kind == PinShared {
		return ErrAlreadyShared
	}
	if r.countPoolLocked(playerID, PinShared) >= r.cfg.SharedLimit {
		return ErrSharedLimit
	}

	// 原地转换：标识、队伍、创建时刻均保持不变，过期时刻仍由原创建时刻推导。
	pin.Kind = PinShared
	r.pins[pinID] = pin
	return nil
}

// Sweep 清理已经过期的共享图钉。
func (r *PinRegistry) Sweep(now time.Time) int {
	r.mu.Lock()
	defer r.mu.Unlock()

	removed := 0
	for pinID, pin := range r.pins {
		if pin.Kind == PinShared && isExpired(pin, r.cfg.SharedTTL, now) {
			delete(r.pins, pinID)
			removed++
		}
	}
	return removed
}

// Get 返回一枚图钉。
func (r *PinRegistry) Get(pinID string) (Pin, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	pin, ok := r.pins[pinID]
	return pin, ok
}

// Count 返回某玩家两个池子的占用数量。
func (r *PinRegistry) Count(playerID string) PinCount {
	r.mu.Lock()
	defer r.mu.Unlock()

	return PinCount{
		Personal: r.countPoolLocked(playerID, PinPersonal),
		Shared:   r.countPoolLocked(playerID, PinShared),
	}
}

// Snapshot 输出一份图钉登记快照。
func (r *PinRegistry) Snapshot() PinSnapshot {
	r.mu.Lock()
	defer r.mu.Unlock()

	teamIDs := make([]string, 0, len(r.teams))
	for teamID := range r.teams {
		teamIDs = append(teamIDs, teamID)
	}
	sort.Strings(teamIDs)

	teams := make([]TeamState, 0, len(teamIDs))
	for _, teamID := range teamIDs {
		teams = append(teams, TeamState{TeamID: teamID, CaptainID: r.teams[teamID]})
	}

	pinIDs := make([]string, 0, len(r.pins))
	for pinID := range r.pins {
		pinIDs = append(pinIDs, pinID)
	}
	sort.Strings(pinIDs)

	pins := make([]Pin, 0, len(pinIDs))
	for _, pinID := range pinIDs {
		pins = append(pins, r.pins[pinID])
	}

	return PinSnapshot{Version: snapshotVersion, Teams: teams, Pins: pins}
}

// Restore 用快照替换整份登记表。
func (r *PinRegistry) Restore(snap PinSnapshot) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if snap.Version != snapshotVersion {
		return ErrInvalidSnapshot
	}

	// 先在新表上完成全部校验与构建，任何一步失败都不触碰旧登记表。
	teams := make(map[string]string, len(snap.Teams))
	for _, team := range snap.Teams {
		if team.TeamID == "" || team.CaptainID == "" {
			return ErrInvalidSnapshot
		}
		if _, duplicated := teams[team.TeamID]; duplicated {
			return ErrInvalidSnapshot
		}
		teams[team.TeamID] = team.CaptainID
	}

	pins := make(map[string]Pin, len(snap.Pins))
	for _, pin := range snap.Pins {
		if pin.PinID == "" || pin.PlayerID == "" || pin.TeamID == "" {
			return ErrInvalidSnapshot
		}
		if pin.Kind != PinPersonal && pin.Kind != PinShared {
			return ErrInvalidSnapshot
		}
		if pin.CreatedAt.IsZero() {
			return ErrInvalidSnapshot
		}
		if _, registered := teams[pin.TeamID]; !registered {
			return ErrInvalidSnapshot
		}
		if _, duplicated := pins[pin.PinID]; duplicated {
			return ErrInvalidSnapshot
		}
		pins[pin.PinID] = pin
	}

	r.teams = teams
	r.pins = pins
	return nil
}
