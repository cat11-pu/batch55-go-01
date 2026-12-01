package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示可执行名、命令名或配置值不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrCommandNotAllowed 表示可执行名不在白名单闭集里。
	ErrCommandNotAllowed = errors.New("command not allowed")
	// ErrShellMetachar 表示参数里出现了必须经 shell 解释的元字符。
	ErrShellMetachar = errors.New("shell metachar")
	// ErrArgQuota 表示参数个数或单个参数长度超限。
	ErrArgQuota = errors.New("arg quota exceeded")
	// ErrDuplicateCommand 表示同名命令重复登记。
	ErrDuplicateCommand = errors.New("duplicate command")
	// ErrStateMismatch 表示快照版本不受支持。
	ErrStateMismatch = errors.New("state mismatch")
)

// Policy 保存整张白名单共享的默认上限。
type Policy struct {
	MaxArgs   int
	MaxArgLen int
}

// Spec 是单条命令的登记信息。
type Spec struct {
	MaxArgs int
}

// Verdict 是一次裁决的落点：归一后的可执行名与出错参数下标。
type Verdict struct {
	Normalized string
	Index      int
}

// CommandRecord 是快照里的一条命令记录。
type CommandRecord struct {
	Name    string
	MaxArgs int
}

// ScreenState 是可以跨重启保存的白名单快照。
type ScreenState struct {
	Version  int
	Commands []CommandRecord
}

// ScreenStats 汇总裁决计数。
type ScreenStats struct {
	Checks  int
	Allowed int
	Denied  int
}

// ArgvScreen 用 argv 数组和白名单闭集裁决命令能否启动。
type ArgvScreen struct {
	policy   Policy
	commands map[string]int
	stats    ScreenStats
}

// NewScreen 按策略创建一个空白名单。
func NewScreen(p Policy) *ArgvScreen { return &ArgvScreen{policy: p} }

// Check 裁决一次进程启动请求。
func (s *ArgvScreen) Check(argv []string) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

// Normalize 把可执行名归一成白名单键。
func (s *ArgvScreen) Normalize(exe string) (string, error) { return "", errNotImplemented }

// Allowed 判断可执行名是否在闭集里。
func (s *ArgvScreen) Allowed(exe string) bool { return false }

// NeedsShell 判断这组参数是否必须经过 shell 才能原样传递。
func (s *ArgvScreen) NeedsShell(argv []string) bool { return false }

// RegisterCommand 登记一条允许启动的命令。
func (s *ArgvScreen) RegisterCommand(name string, spec Spec) error { return errNotImplemented }

// Limits 返回生效的参数个数与单参数长度上限。
func (s *ArgvScreen) Limits() (maxArgs, maxLen int) { return 0, 0 }

// Snapshot 返回白名单快照。
func (s *ArgvScreen) Snapshot() (ScreenState, error) { return ScreenState{}, errNotImplemented }

// Restore 从快照恢复白名单。
func (s *ArgvScreen) Restore(state ScreenState) error { return errNotImplemented }

// Stats 返回累计裁决计数。
func (s *ArgvScreen) Stats() ScreenStats { return ScreenStats{} }
