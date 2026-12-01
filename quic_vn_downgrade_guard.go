package task

import (
	"errors"
	"sort"
	"sync"
)

var (
	// ErrInvalidInput 表示参数或配置不满足账本约定。
	ErrInvalidInput = errors.New("invalid input")
	// ErrNoSession 表示还没有登记任何连接。
	ErrNoSession = errors.New("no session opened")
	// ErrAlreadyOpen 表示当前账本已经登记过连接。
	ErrAlreadyOpen = errors.New("connection already opened")
	// ErrStateVersion 表示快照版本不受支持。
	ErrStateVersion = errors.New("unsupported state version")
)

const (
	// stateVersion 是快照格式的固定版本号。
	stateVersion = 1
	// minVNPacketLen 是版本协商报文的最小长度。
	minVNPacketLen = 41
	// versionFieldOffset 是长头版本字段的起始偏移。
	versionFieldOffset = 1
	// dcidLenOffset 是 DCID 长度字节的偏移。
	dcidLenOffset = 5
	// cidStartOffset 是 DCID 内容的起始偏移。
	cidStartOffset = 6
)

// 版本协商裁决的分类。
const (
	VerdictAccepted  = "accepted"
	VerdictMalformed = "malformed"
	VerdictWrongCID  = "wrong_cid"
	VerdictWrongPeer = "wrong_peer"
	VerdictNoCommon  = "no_common"
	VerdictReplay    = "replay"
	VerdictLate      = "late"
)

// VNConfig 是连接建立前固定的版本策略。
type VNConfig struct {
	CurrentVersion    uint32
	VersionLowerBound uint32
	LocalPriority     []uint32
	DisabledVersions  []uint32
}

// VNReport 是一次版本协商报文的裁决结果。
type VNReport struct {
	Verdict        string
	Selected       uint32
	CurrentVersion uint32
	Candidates     int
}

// VNStats 汇总账本累计的裁决计数。
type VNStats struct {
	Adjudications int
	Malformed     int
	WrongCID      int
	WrongPeer     int
	NoCommon      int
	Replay        int
	Late          int
	Switches      int
}

// VNState 是可导出的协商账本状态。
type VNState struct {
	Version        int
	Peer           string
	TargetCID      string
	Proposed       []uint32
	CurrentVersion uint32
	LowerBound     uint32
	Priority       []uint32
	Disabled       []uint32
	Authenticated  bool
	Switched       bool
	Stats          VNStats
}

// VersionNegotiationGuard 负责连接建立期的版本协商准入。
type VersionNegotiationGuard struct {
	mu sync.Mutex

	cfg VNConfig

	opened        bool
	peer          string
	targetCID     string
	proposed      []uint32
	current       uint32
	authenticated bool
	switched      bool

	stats VNStats
}

// NewVersionNegotiationGuard 按版本策略创建账本。
func NewVersionNegotiationGuard(cfg VNConfig) *VersionNegotiationGuard {
	copied := VNConfig{
		CurrentVersion:    cfg.CurrentVersion,
		VersionLowerBound: cfg.VersionLowerBound,
		LocalPriority:     append([]uint32(nil), cfg.LocalPriority...),
		DisabledVersions:  append([]uint32(nil), cfg.DisabledVersions...),
	}
	return &VersionNegotiationGuard{cfg: copied}
}

// OpenConnection 在发出 Initial 时登记来源、目标 CID 与提议版本集合。
func (g *VersionNegotiationGuard) OpenConnection(peer, targetCID string, proposed []uint32) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.opened {
		return ErrAlreadyOpen
	}

	if peer == "" || targetCID == "" || len(proposed) == 0 {
		return ErrInvalidInput
	}

	seen := make(map[uint32]struct{}, len(proposed))
	for _, version := range proposed {
		if version == 0 {
			return ErrInvalidInput
		}
		if _, dup := seen[version]; dup {
			return ErrInvalidInput
		}
		seen[version] = struct{}{}
	}

	if g.cfg.CurrentVersion == 0 || len(g.cfg.LocalPriority) == 0 {
		return ErrInvalidInput
	}

	prioritySeen := make(map[uint32]struct{}, len(g.cfg.LocalPriority))
	for _, version := range g.cfg.LocalPriority {
		if _, dup := prioritySeen[version]; dup {
			return ErrInvalidInput
		}
		prioritySeen[version] = struct{}{}
	}

	g.peer = peer
	g.targetCID = targetCID
	g.proposed = append([]uint32(nil), proposed...)
	g.current = g.cfg.CurrentVersion
	g.opened = true
	return nil
}

// OnVersionNegotiation 对到达的版本协商报文做准入裁决。
func (g *VersionNegotiationGuard) OnVersionNegotiation(peer string, packet []byte) (VNReport, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !g.opened {
		return VNReport{}, ErrNoSession
	}

	// 1. 报文结构校验，任何一项不满足都整包丢弃。
	if !wellFormedVNPacket(packet) {
		return g.recordDrop(VerdictMalformed), nil
	}

	// 2. DCID 必须与当前 Initial 的目标连接 ID 逐字节一致。
	dcidLen := int(packet[dcidLenOffset])
	dcid := string(packet[cidStartOffset : cidStartOffset+dcidLen])
	if dcid != g.targetCID {
		return g.recordDrop(VerdictWrongCID), nil
	}

	// 3. 来源必须与 Initial 的来源一致。
	if peer != g.peer {
		return g.recordDrop(VerdictWrongPeer), nil
	}

	// 4. 认证通过后的报文一律 Late，已经切换过的后续报文一律 Replay，
	//    列表内容不再参与任何决策。
	if g.authenticated {
		return g.recordDrop(VerdictLate), nil
	}
	if g.switched {
		return g.recordDrop(VerdictReplay), nil
	}

	scidLen := int(packet[cidStartOffset+dcidLen])
	body := packet[cidStartOffset+dcidLen+1+scidLen:]

	// 5. 过滤不可用版本，构造本次可用候选集合。
	disabled := make(map[uint32]struct{}, len(g.cfg.DisabledVersions))
	for _, version := range g.cfg.DisabledVersions {
		disabled[version] = struct{}{}
	}
	proposedSet := make(map[uint32]struct{}, len(g.proposed))
	for _, version := range g.proposed {
		proposedSet[version] = struct{}{}
	}

	available := make(map[uint32]struct{})
	for i := 0; i+4 <= len(body); i += 4 {
		version := uint32(body[i])<<24 | uint32(body[i+1])<<16 |
			uint32(body[i+2])<<8 | uint32(body[i+3])
		if version == 0 {
			continue
		}
		if _, dup := available[version]; dup {
			continue
		}
		if _, ok := proposedSet[version]; !ok {
			continue
		}
		if version < g.cfg.VersionLowerBound {
			continue
		}
		if _, bad := disabled[version]; bad {
			continue
		}
		if version == g.current {
			continue
		}
		available[version] = struct{}{}
	}

	if len(available) == 0 {
		return g.recordDrop(VerdictNoCommon), nil
	}

	// 6. 只按本地优先级顺序选择第一个落在可用集合里的版本。
	var selected uint32
	matched := false
	for _, version := range g.cfg.LocalPriority {
		if _, ok := available[version]; ok {
			selected = version
			matched = true
			break
		}
	}
	if !matched {
		return g.recordDrop(VerdictNoCommon), nil
	}

	g.current = selected
	g.switched = true
	g.stats.Adjudications++
	g.stats.Switches++

	return VNReport{
		Verdict:        VerdictAccepted,
		Selected:       selected,
		CurrentVersion: g.current,
		Candidates:     len(available),
	}, nil
}

// MarkAuthenticated 在首个认证包通过后封死版本切换。
func (g *VersionNegotiationGuard) MarkAuthenticated() error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !g.opened {
		return ErrNoSession
	}
	g.authenticated = true
	return nil
}

// CurrentVersion 返回当前生效版本。
func (g *VersionNegotiationGuard) CurrentVersion() uint32 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.current
}

// TargetCID 返回当前 Initial 的目标连接 ID。
func (g *VersionNegotiationGuard) TargetCID() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.targetCID
}

// Proposed 返回客户端提议过的版本集合。
func (g *VersionNegotiationGuard) Proposed() []uint32 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]uint32(nil), g.proposed...)
}

// Authenticated 返回认证标记。
func (g *VersionNegotiationGuard) Authenticated() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.authenticated
}

// Switched 返回是否已经发生过版本切换。
func (g *VersionNegotiationGuard) Switched() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.switched
}

// AllowedVersions 返回提议集合中不低于下限且未被禁用的版本。
func (g *VersionNegotiationGuard) AllowedVersions() []uint32 {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !g.opened {
		return nil
	}

	disabled := make(map[uint32]struct{}, len(g.cfg.DisabledVersions))
	for _, version := range g.cfg.DisabledVersions {
		disabled[version] = struct{}{}
	}

	allowed := make([]uint32, 0, len(g.proposed))
	for _, version := range g.proposed {
		if version < g.cfg.VersionLowerBound {
			continue
		}
		if _, bad := disabled[version]; bad {
			continue
		}
		allowed = append(allowed, version)
	}
	sort.Slice(allowed, func(i, j int) bool { return allowed[i] < allowed[j] })
	return allowed
}

// Stats 返回累计计数。
func (g *VersionNegotiationGuard) Stats() VNStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.stats
}

// Snapshot 导出协商账本。
func (g *VersionNegotiationGuard) Snapshot() (VNState, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !g.opened {
		return VNState{}, ErrNoSession
	}

	return VNState{
		Version:        stateVersion,
		Peer:           g.peer,
		TargetCID:      g.targetCID,
		Proposed:       append([]uint32(nil), g.proposed...),
		CurrentVersion: g.current,
		LowerBound:     g.cfg.VersionLowerBound,
		Priority:       append([]uint32(nil), g.cfg.LocalPriority...),
		Disabled:       append([]uint32(nil), g.cfg.DisabledVersions...),
		Authenticated:  g.authenticated,
		Switched:       g.switched,
		Stats:          g.stats,
	}, nil
}

// Restore 从快照恢复协商账本。
func (g *VersionNegotiationGuard) Restore(st VNState) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if st.Version != stateVersion {
		return ErrStateVersion
	}
	if st.Peer == "" || st.TargetCID == "" || len(st.Proposed) == 0 || len(st.Priority) == 0 {
		return ErrInvalidInput
	}

	g.opened = true
	g.peer = st.Peer
	g.targetCID = st.TargetCID
	g.proposed = append([]uint32(nil), st.Proposed...)
	g.current = st.CurrentVersion
	g.authenticated = st.Authenticated
	g.switched = st.Switched
	g.stats = st.Stats
	g.cfg = VNConfig{
		CurrentVersion:    st.CurrentVersion,
		VersionLowerBound: st.LowerBound,
		LocalPriority:     append([]uint32(nil), st.Priority...),
		DisabledVersions:  append([]uint32(nil), st.Disabled...),
	}
	return nil
}

// recordDrop 在同一把锁内把一次裁决落到唯一的丢弃分类。
func (g *VersionNegotiationGuard) recordDrop(verdict string) VNReport {
	g.stats.Adjudications++
	switch verdict {
	case VerdictMalformed:
		g.stats.Malformed++
	case VerdictWrongCID:
		g.stats.WrongCID++
	case VerdictWrongPeer:
		g.stats.WrongPeer++
	case VerdictNoCommon:
		g.stats.NoCommon++
	case VerdictReplay:
		g.stats.Replay++
	case VerdictLate:
		g.stats.Late++
	}
	return VNReport{Verdict: verdict, CurrentVersion: g.current}
}

// wellFormedVNPacket 校验版本协商报文的结构，不解析任何版本语义。
func wellFormedVNPacket(packet []byte) bool {
	if len(packet) < minVNPacketLen {
		return false
	}
	// 首字节必须是长头形式（最高位置位）。
	if packet[0]&0x80 == 0 {
		return false
	}
	// 版本协商报文的版本字段必须全 0。
	if packet[versionFieldOffset] != 0 || packet[versionFieldOffset+1] != 0 ||
		packet[versionFieldOffset+2] != 0 || packet[versionFieldOffset+3] != 0 {
		return false
	}

	dcidLen := int(packet[dcidLenOffset])
	if dcidLen > 255 || cidStartOffset+dcidLen >= len(packet) {
		return false
	}
	scidLenOffset := cidStartOffset + dcidLen
	scidLen := int(packet[scidLenOffset])
	if scidLen > 255 || scidLenOffset+1+scidLen > len(packet) {
		return false
	}

	body := packet[scidLenOffset+1+scidLen:]
	return len(body)%4 == 0
}
