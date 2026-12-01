package task

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sort"
	"strings"
	"sync"
)

const (
	// KeyUnloaded 表示 EVM 密钥尚未加载。
	KeyUnloaded = "unloaded"
	// KeyLoaded 表示 EVM 密钥已经加载。
	KeyLoaded = "loaded"
	// KeyRotating 表示新旧密钥正在轮换。
	KeyRotating = "rotating"

	// VerdictValid 表示标记与当前受保护清单一致。
	VerdictValid = "valid"
	// VerdictInvalid 表示标记校验不通过。
	VerdictInvalid = "invalid"
	// VerdictUnknown 表示缺少密钥，无法判断。
	VerdictUnknown = "unknown"
	// VerdictUnprotected 表示文件没有标记。
	VerdictUnprotected = "unprotected"
)

var (
	// ErrInvalidInput 表示属性名、路径或密钥材料不符合要求。
	ErrInvalidInput = errors.New("invalid input")
	// ErrNoKey 表示 EVM 密钥尚未加载。
	ErrNoKey = errors.New("no key loaded")
	// ErrKeyLoaded 表示密钥已经加载，需要走轮换。
	ErrKeyLoaded = errors.New("key already loaded")
	// ErrRotationActive 表示轮换已经开始。
	ErrRotationActive = errors.New("rotation active")
	// ErrNoRotation 表示当前没有进行中的轮换。
	ErrNoRotation = errors.New("no rotation")
	// ErrUnknownMark 表示文件没有完整性标记。
	ErrUnknownMark = errors.New("unknown mark")
)

// EvmMark 是一个文件的完整性标记。
type EvmMark struct {
	Path  string
	Attrs map[string][]byte
	MAC   string
}

// GuardStats 汇总判定与标记计数。
type GuardStats struct {
	Valid       int
	Invalid     int
	Unknown     int
	Unprotected int
	Marks       int
	Rotations   int
}

// GuardSnapshot 是密钥、清单与标记表的可持久化快照。
type GuardSnapshot struct {
	Version   int
	State     string
	Protected []string
	Current   []byte
	Old       []byte
	Marks     []EvmMark
}

// EvmXattrGuard 校验受保护扩展属性的 HMAC 并管理密钥代际。
type EvmXattrGuard struct {
	mu        sync.RWMutex
	state     string
	current   []byte
	old       []byte
	protected []string
	marks     map[string]EvmMark
	stats     GuardStats
}

// NewEvmXattrGuard 创建一个未加载密钥的守卫。
func NewEvmXattrGuard() *EvmXattrGuard {
	return &EvmXattrGuard{
		state: KeyUnloaded,
		marks: make(map[string]EvmMark),
	}
}

// LoadKey 加载当前密钥。
func (g *EvmXattrGuard) LoadKey(key []byte) error {
	if len(key) == 0 {
		return ErrInvalidInput
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	switch g.keyStateLocked() {
	case KeyUnloaded:
		g.current = cloneBytes(key)
		g.old = nil
		g.state = KeyLoaded
		return nil
	case KeyRotating:
		return ErrRotationActive
	default:
		return ErrKeyLoaded
	}
}

// BeginRotation 开始新旧密钥轮换。
func (g *EvmXattrGuard) BeginRotation(next []byte) error {
	if len(next) == 0 {
		return ErrInvalidInput
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	switch g.keyStateLocked() {
	case KeyUnloaded:
		return ErrNoKey
	case KeyRotating:
		return ErrRotationActive
	default:
		g.old = cloneBytes(g.current)
		g.current = cloneBytes(next)
		g.state = KeyRotating
		g.stats.Rotations++
		return nil
	}
}

// EndRotation 结束轮换并丢弃旧密钥。
func (g *EvmXattrGuard) EndRotation() error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.keyStateLocked() != KeyRotating {
		return ErrNoRotation
	}

	clear(g.old)
	g.old = nil
	g.state = KeyLoaded
	return nil
}

// KeyState 返回密钥状态。
func (g *EvmXattrGuard) KeyState() string {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.keyStateLocked()
}

// SetProtected 设置受保护属性名清单。
func (g *EvmXattrGuard) SetProtected(names []string) error {
	protected, err := normalizeProtected(names)
	if err != nil {
		return err
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.protected = protected
	return nil
}

// Protected 返回受保护属性名清单副本。
func (g *EvmXattrGuard) Protected() []string {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return cloneStrings(g.protected)
}

// Mark 为一个文件计算并保存完整性标记。
func (g *EvmXattrGuard) Mark(path string, attrs map[string][]byte) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", ErrInvalidInput
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if g.keyStateLocked() == KeyUnloaded {
		return "", ErrNoKey
	}

	g.ensureMarksLocked()
	copiedAttrs := cloneAttrs(attrs)
	mac := g.macLocked(g.current, copiedAttrs)
	g.marks[path] = EvmMark{
		Path:  path,
		Attrs: copiedAttrs,
		MAC:   mac,
	}
	return mac, nil
}

// SetAttrs 替换文件当前的属性集合，不重算标记。
func (g *EvmXattrGuard) SetAttrs(path string, attrs map[string][]byte) error {
	if strings.TrimSpace(path) == "" {
		return ErrInvalidInput
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	mark, ok := g.marks[path]
	if !ok {
		return ErrUnknownMark
	}
	mark.Attrs = cloneAttrs(attrs)
	g.marks[path] = mark
	return nil
}

// Verify 校验一个文件的完整性标记。
func (g *EvmXattrGuard) Verify(path string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	state := g.keyStateLocked()
	if state == KeyUnloaded {
		g.stats.Unknown++
		return VerdictUnknown, nil
	}

	mark, ok := g.marks[path]
	if !ok {
		g.stats.Unprotected++
		return VerdictUnprotected, nil
	}

	if hmac.Equal([]byte(g.macLocked(g.current, mark.Attrs)), []byte(mark.MAC)) {
		g.stats.Valid++
		return VerdictValid, nil
	}
	if state == KeyRotating && len(g.old) > 0 &&
		hmac.Equal([]byte(g.macLocked(g.old, mark.Attrs)), []byte(mark.MAC)) {
		g.stats.Valid++
		return VerdictValid, nil
	}

	g.stats.Invalid++
	return VerdictInvalid, nil
}

// Remove 删除一个文件的标记。
func (g *EvmXattrGuard) Remove(path string) error {
	if strings.TrimSpace(path) == "" {
		return ErrInvalidInput
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.marks, path)
	return nil
}

// Files 返回有标记的文件路径。
func (g *EvmXattrGuard) Files() []string {
	g.mu.RLock()
	defer g.mu.RUnlock()

	files := make([]string, 0, len(g.marks))
	for path := range g.marks {
		files = append(files, path)
	}
	sort.Strings(files)
	return files
}

// Stats 返回判定与标记计数。
func (g *EvmXattrGuard) Stats() GuardStats {
	g.mu.RLock()
	defer g.mu.RUnlock()

	stats := g.stats
	stats.Marks = len(g.marks)
	return stats
}

// Snapshot 导出密钥、清单与标记表。
func (g *EvmXattrGuard) Snapshot() GuardSnapshot {
	g.mu.RLock()
	defer g.mu.RUnlock()

	files := make([]string, 0, len(g.marks))
	for path := range g.marks {
		files = append(files, path)
	}
	sort.Strings(files)

	marks := make([]EvmMark, 0, len(files))
	for _, path := range files {
		mark := g.marks[path]
		marks = append(marks, EvmMark{
			Path:  mark.Path,
			Attrs: cloneAttrs(mark.Attrs),
			MAC:   mark.MAC,
		})
	}

	return GuardSnapshot{
		Version:   1,
		State:     g.keyStateLocked(),
		Protected: cloneStrings(g.protected),
		Current:   cloneBytes(g.current),
		Old:       cloneBytes(g.old),
		Marks:     marks,
	}
}

// Restore 从快照恢复状态。
func (g *EvmXattrGuard) Restore(snap GuardSnapshot) error {
	if snap.Version != 1 || !validKeyState(snap.State) {
		return ErrInvalidInput
	}

	current := cloneBytes(snap.Current)
	old := cloneBytes(snap.Old)
	switch snap.State {
	case KeyUnloaded:
		if len(current) != 0 || len(old) != 0 {
			return ErrInvalidInput
		}
		current = nil
		old = nil
	case KeyLoaded:
		if len(current) == 0 || len(old) != 0 {
			return ErrInvalidInput
		}
	case KeyRotating:
		if len(current) == 0 || len(old) == 0 {
			return ErrInvalidInput
		}
	}

	var protected []string
	if len(snap.Protected) > 0 {
		var err error
		protected, err = normalizeProtected(snap.Protected)
		if err != nil {
			return ErrInvalidInput
		}
	}

	marks := make(map[string]EvmMark, len(snap.Marks))
	for _, mark := range snap.Marks {
		marks[mark.Path] = EvmMark{
			Path:  mark.Path,
			Attrs: cloneAttrs(mark.Attrs),
			MAC:   mark.MAC,
		}
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.state = snap.State
	g.current = current
	g.old = old
	g.protected = protected
	g.marks = marks
	g.stats = GuardStats{}
	return nil
}

func (g *EvmXattrGuard) keyStateLocked() string {
	if g.state == "" {
		return KeyUnloaded
	}
	return g.state
}

func (g *EvmXattrGuard) ensureMarksLocked() {
	if g.marks == nil {
		g.marks = make(map[string]EvmMark)
	}
}

func (g *EvmXattrGuard) macLocked(key []byte, attrs map[string][]byte) string {
	mac := hmac.New(sha256.New, key)
	for _, name := range g.protected {
		mac.Write([]byte(name))
		mac.Write([]byte{0})
		mac.Write(attrs[name])
		mac.Write([]byte{0})
	}
	return hex.EncodeToString(mac.Sum(nil))
}

func normalizeProtected(names []string) ([]string, error) {
	if len(names) == 0 {
		return nil, ErrInvalidInput
	}

	seen := make(map[string]struct{}, len(names))
	protected := make([]string, 0, len(names))
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" {
			return nil, ErrInvalidInput
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		protected = append(protected, name)
	}
	sort.Strings(protected)
	return protected, nil
}

func validKeyState(state string) bool {
	switch state {
	case KeyUnloaded, KeyLoaded, KeyRotating:
		return true
	default:
		return false
	}
}

func cloneBytes(in []byte) []byte {
	if in == nil {
		return nil
	}
	out := make([]byte, len(in))
	copy(out, in)
	return out
}

func cloneStrings(in []string) []string {
	if in == nil {
		return nil
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func cloneAttrs(attrs map[string][]byte) map[string][]byte {
	if attrs == nil {
		return nil
	}
	out := make(map[string][]byte, len(attrs))
	for name, value := range attrs {
		out[name] = cloneBytes(value)
	}
	return out
}
