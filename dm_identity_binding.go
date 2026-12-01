package task

import (
	"errors"
	"sort"
	"sync"
)

var (
	// ErrInvalidInput 表示入参不满足基本形态。
	ErrInvalidInput = errors.New("invalid input")
	// ErrNameBusy 表示设备名已被占用或正在创建。
	ErrNameBusy = errors.New("device name busy")
	// ErrUnknownName 表示设备名没有对应的活动设备。
	ErrUnknownName = errors.New("unknown device name")
	// ErrUuidMismatch 表示调用方钉扎的 uuid 与当前设备不一致。
	ErrUuidMismatch = errors.New("uuid mismatch")
	// ErrUuidTaken 表示 uuid 已被活动设备或墓碑占用。
	ErrUuidTaken = errors.New("uuid taken")
)

// Device 是一个活动块设备。
type Device struct {
	Name   string
	UUID   string
	Size   uint64
	Serial string
}

// Tombstone 记录已删除设备的 uuid 与删除序号。
type Tombstone struct {
	UUID      string
	Name      string
	DeleteSeq uint64
}

// BindingStats 汇总当前状态。
type BindingStats struct {
	Devices    int
	Tombstones int
	Opens      int
	Deletions  uint64
}

// BindingSnapshot 是导出状态。
type BindingSnapshot struct {
	Version    int
	Devices    []Device
	Tombstones []Tombstone
	Deletions  uint64
	Opens      map[string]int
}

// DeviceIdentityBinding 负责设备名与 uuid 的身份绑定。
// 所有读写都经由同一把 mu 串行化：创建、打开、删除互斥，
// 因此同名并发创建只会有一个调用成功。
type DeviceIdentityBinding struct {
	mu sync.Mutex

	// devices 按名字保存活动设备。
	devices map[string]Device
	// tombstones 按 uuid 保存删除墓碑，一经写入永不删除或改写。
	tombstones map[string]Tombstone
	// opens 按名字累计成功打开次数，仅对活动设备保留键。
	opens map[string]int

	// deletions 是已执行的删除总数，同时充当单调递增的删除序号来源。
	deletions uint64
}

// NewDeviceIdentityBinding 创建一个绑定表。
func NewDeviceIdentityBinding() *DeviceIdentityBinding {
	return &DeviceIdentityBinding{
		devices:    make(map[string]Device),
		tombstones: make(map[string]Tombstone),
		opens:      make(map[string]int),
	}
}

// Create 用给定的名字与 uuid 建立一台设备。
// 名字与 uuid 均不能为空；名字必须未被活动设备占用；
// uuid 不能与任何活动设备或墓碑重复。任何校验失败都不会写入状态。
func (b *DeviceIdentityBinding) Create(name, uuid string) error {
	if name == "" || uuid == "" {
		return ErrInvalidInput
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if _, ok := b.devices[name]; ok {
		return ErrNameBusy
	}
	if _, ok := deviceByUUID(b.devices, uuid); ok {
		return ErrUuidTaken
	}
	if _, ok := b.tombstones[uuid]; ok {
		return ErrUuidTaken
	}

	b.devices[name] = Device{Name: name, UUID: uuid}
	return nil
}

// Open 按名字打开设备，并核对调用方钉扎的 uuid。
// 名字不存在（含已删除）返回 ErrUnknownName；uuid 不一致返回
// ErrUuidMismatch 且不返回设备内容、不计打开次数。只有成功打开才累计计数。
func (b *DeviceIdentityBinding) Open(name, pinnedUUID string) (Device, error) {
	if name == "" || pinnedUUID == "" {
		return Device{}, ErrInvalidInput
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	dev, ok := b.devices[name]
	if !ok {
		return Device{}, ErrUnknownName
	}
	if dev.UUID != pinnedUUID {
		return Device{}, ErrUuidMismatch
	}

	b.opens[name]++
	return dev, nil
}

// Delete 删除活动设备并写入墓碑。墓碑保留删除时的名字与
// 单调递增的删除序号，且永久占用该 uuid。不存在或已删除的名字返回
// ErrUnknownName。
func (b *DeviceIdentityBinding) Delete(name string) error {
	if name == "" {
		return ErrUnknownName
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	dev, ok := b.devices[name]
	if !ok {
		return ErrUnknownName
	}

	b.deletions++
	b.tombstones[dev.UUID] = Tombstone{
		UUID:      dev.UUID,
		Name:      name,
		DeleteSeq: b.deletions,
	}
	delete(b.devices, name)
	delete(b.opens, name)
	return nil
}

// Tombstone 按 uuid 查询删除记录，返回墓碑副本。
func (b *DeviceIdentityBinding) Tombstone(uuid string) (Tombstone, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()

	ts, ok := b.tombstones[uuid]
	return ts, ok
}

// Get 按名字查询活动设备，返回副本，调用方修改副本不影响内部状态。
func (b *DeviceIdentityBinding) Get(name string) (Device, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()

	dev, ok := b.devices[name]
	return dev, ok
}

// List 返回活动设备的副本，按名字排序。
func (b *DeviceIdentityBinding) List() []Device {
	b.mu.Lock()
	defer b.mu.Unlock()

	out := make([]Device, 0, len(b.devices))
	for _, dev := range b.devices {
		out = append(out, dev)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// OpenCount 返回设备被成功打开的次数；未知名字（含已删除）返回零。
func (b *DeviceIdentityBinding) OpenCount(name string) int {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.opens[name]
}

// SetGeometry 设置活动设备的容量与序列号，未知名字返回 ErrUnknownName。
func (b *DeviceIdentityBinding) SetGeometry(name string, size uint64, serial string) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	dev, ok := b.devices[name]
	if !ok {
		return ErrUnknownName
	}
	dev.Size = size
	dev.Serial = serial
	b.devices[name] = dev
	return nil
}

// UUIDs 返回活动设备与墓碑占用的全部 uuid，排序并去重。
// uuid 占用集合只增不减。
func (b *DeviceIdentityBinding) UUIDs() []string {
	b.mu.Lock()
	defer b.mu.Unlock()

	seen := make(map[string]struct{}, len(b.devices)+len(b.tombstones))
	for _, dev := range b.devices {
		seen[dev.UUID] = struct{}{}
	}
	for uuid := range b.tombstones {
		seen[uuid] = struct{}{}
	}

	out := make([]string, 0, len(seen))
	for uuid := range seen {
		out = append(out, uuid)
	}
	sort.Strings(out)
	return out
}

// Stats 返回状态汇总。
func (b *DeviceIdentityBinding) Stats() BindingStats {
	b.mu.Lock()
	defer b.mu.Unlock()

	var opens int
	for _, count := range b.opens {
		opens += count
	}
	return BindingStats{
		Devices:    len(b.devices),
		Tombstones: len(b.tombstones),
		Opens:      opens,
		Deletions:  b.deletions,
	}
}

// Snapshot 导出当前状态：版本号、活动设备、墓碑、删除序号与打开次数。
// 返回的切片与映射均为深拷贝，调用方后续修改不影响绑定表。
func (b *DeviceIdentityBinding) Snapshot() BindingSnapshot {
	b.mu.Lock()
	defer b.mu.Unlock()

	devices := make([]Device, 0, len(b.devices))
	for _, dev := range b.devices {
		devices = append(devices, dev)
	}
	sort.Slice(devices, func(i, j int) bool { return devices[i].Name < devices[j].Name })

	tombstones := make([]Tombstone, 0, len(b.tombstones))
	for _, ts := range b.tombstones {
		tombstones = append(tombstones, ts)
	}
	sort.Slice(tombstones, func(i, j int) bool {
		return tombstones[i].DeleteSeq < tombstones[j].DeleteSeq
	})

	opens := make(map[string]int, len(b.opens))
	for name, count := range b.opens {
		opens[name] = count
	}

	return BindingSnapshot{
		Version:    1,
		Devices:    devices,
		Tombstones: tombstones,
		Deletions:  b.deletions,
		Opens:      opens,
	}
}

// Restore 从快照恢复状态。仅接受版本 1；快照自身若包含空名字、
// 空 uuid、重复 uuid 或悬空打开计数等破坏不变量的数据，同样返回
// ErrInvalidInput。所有校验通过后才整体替换内部状态，失败时原状态保持不变。
func (b *DeviceIdentityBinding) Restore(snap BindingSnapshot) error {
	if snap.Version != 1 {
		return ErrInvalidInput
	}

	devices := make(map[string]Device, len(snap.Devices))
	tombstones := make(map[string]Tombstone, len(snap.Tombstones))
	opens := make(map[string]int, len(snap.Opens))

	for _, dev := range snap.Devices {
		if dev.Name == "" || dev.UUID == "" {
			return ErrInvalidInput
		}
		if _, dup := devices[dev.Name]; dup {
			return ErrInvalidInput
		}
		if _, taken := deviceByUUID(devices, dev.UUID); taken {
			return ErrInvalidInput
		}
		if _, buried := tombstones[dev.UUID]; buried {
			return ErrInvalidInput
		}
		devices[dev.Name] = dev
	}

	for _, ts := range snap.Tombstones {
		if ts.UUID == "" || ts.Name == "" || ts.DeleteSeq == 0 {
			return ErrInvalidInput
		}
		if _, buried := tombstones[ts.UUID]; buried {
			return ErrInvalidInput
		}
		if _, taken := deviceByUUID(devices, ts.UUID); taken {
			return ErrInvalidInput
		}
		tombstones[ts.UUID] = ts
	}

	for name, count := range snap.Opens {
		if name == "" || count < 0 {
			return ErrInvalidInput
		}
		if _, ok := devices[name]; !ok {
			return ErrInvalidInput
		}
		opens[name] = count
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	b.devices = devices
	b.tombstones = tombstones
	b.opens = opens
	b.deletions = snap.Deletions
	return nil
}

// deviceByUUID 在活动设备映射中按 uuid 查找。
func deviceByUUID(devices map[string]Device, uuid string) (Device, bool) {
	for _, dev := range devices {
		if dev.UUID == uuid {
			return dev, true
		}
	}
	return Device{}, false
}
