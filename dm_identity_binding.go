package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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
type DeviceIdentityBinding struct{}

// NewDeviceIdentityBinding 创建一个绑定表。
func NewDeviceIdentityBinding() *DeviceIdentityBinding { return &DeviceIdentityBinding{} }

// Create 用给定的名字与 uuid 建立一台设备。
func (b *DeviceIdentityBinding) Create(name, uuid string) error { return errNotImplemented }

// Open 按名字打开设备，并核对调用方钉扎的 uuid。
func (b *DeviceIdentityBinding) Open(name, pinnedUUID string) (Device, error) {
	return Device{}, errNotImplemented
}

// Delete 删除设备并留下墓碑。
func (b *DeviceIdentityBinding) Delete(name string) error { return errNotImplemented }

// Tombstone 按 uuid 查询删除记录。
func (b *DeviceIdentityBinding) Tombstone(uuid string) (Tombstone, bool) {
	return Tombstone{}, false
}

// Get 按名字查询活动设备。
func (b *DeviceIdentityBinding) Get(name string) (Device, bool) { return Device{}, false }

// List 返回活动设备的副本，按名字排序。
func (b *DeviceIdentityBinding) List() []Device { return nil }

// OpenCount 返回设备被成功打开的次数。
func (b *DeviceIdentityBinding) OpenCount(name string) int { return 0 }

// SetGeometry 设置设备的容量与序列号。
func (b *DeviceIdentityBinding) SetGeometry(name string, size uint64, serial string) error {
	return errNotImplemented
}

// UUIDs 返回活动设备与墓碑占用的全部 uuid。
func (b *DeviceIdentityBinding) UUIDs() []string { return nil }

// Stats 返回状态汇总。
func (b *DeviceIdentityBinding) Stats() BindingStats { return BindingStats{} }

// Snapshot 导出当前状态。
func (b *DeviceIdentityBinding) Snapshot() BindingSnapshot { return BindingSnapshot{} }

// Restore 从快照恢复状态。
func (b *DeviceIdentityBinding) Restore(snap BindingSnapshot) error { return errNotImplemented }
