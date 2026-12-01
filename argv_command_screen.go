package task

import (
	"errors"
	"sort"
	"strings"
	"sync"
	"unicode"
)

var (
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

const (
	// argvScreenDefaultMaxArgs 是策略未给出正上限时的默认参数个数上限。
	argvScreenDefaultMaxArgs = 32
	// argvScreenDefaultMaxLen 是策略未给出正上限时的默认单参数字节上限。
	argvScreenDefaultMaxLen = 1024
	// argvScreenStateVersion 是当前快照格式版本。
	argvScreenStateVersion = 1
)

// argvScreenMetaChars 是裁决规则明确列出的 shell 元字符：
// 分号、&、竖线、美元符、反引号、换行、回车。
const argvScreenMetaChars = ";|&$`\n\r"

// argvScreenShellExtraChars 是 NeedsShell 额外识别的引号、反斜杠与通配符。
const argvScreenShellExtraChars = "\"'\\*?["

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
// Index 为 -1 表示裁决放行、没有出错参数；否则指向 argv 中的下标。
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
	mu       sync.Mutex
	policy   Policy
	commands map[string]int
	stats    ScreenStats
}

// NewScreen 按策略创建一个空白名单。
func NewScreen(p Policy) *ArgvScreen {
	return &ArgvScreen{
		policy:   p,
		commands: make(map[string]int),
	}
}

// Normalize 把可执行名归一成白名单键：去首尾空白后取最后一个斜杠后的 basename。
func (s *ArgvScreen) Normalize(exe string) (string, error) {
	name := strings.TrimSpace(exe)
	if name == "" {
		return "", ErrInvalidInput
	}
	if strings.IndexByte(name, 0) >= 0 {
		return "", ErrInvalidInput
	}
	if strings.HasSuffix(name, "/") {
		return "", ErrInvalidInput
	}
	if slash := strings.LastIndexByte(name, '/'); slash >= 0 {
		name = name[slash+1:]
	}
	if name == "." || name == ".." {
		return "", ErrInvalidInput
	}
	return name, nil
}

// Allowed 判断可执行名归一后是否在白名单闭集里。
func (s *ArgvScreen) Allowed(exe string) bool {
	normalized, err := s.Normalize(exe)
	if err != nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.commands[normalized]
	return ok
}

// NeedsShell 判断这组 argv 是否包含必须经过 shell 才能原样传递的元素。
func (s *ArgvScreen) NeedsShell(argv []string) bool {
	for _, arg := range argv {
		if argvScreenArgNeedsShell(arg) {
			return true
		}
	}
	return false
}

// RegisterCommand 登记一条允许启动的命令。
func (s *ArgvScreen) RegisterCommand(name string, spec Spec) error {
	if !argvScreenValidCommandName(name) {
		return ErrInvalidInput
	}
	if spec.MaxArgs < 0 {
		return ErrInvalidInput
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.commands[name]; exists {
		return ErrDuplicateCommand
	}
	s.commands[name] = spec.MaxArgs
	return nil
}

// Limits 返回生效的参数个数与单参数长度上限。策略上限为正时采用策略值，
// 否则回落到默认的 32 个参数与 1024 字节。
func (s *ArgvScreen) Limits() (maxArgs, maxLen int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.effectiveLimits()
}

// Check 裁决一次进程启动请求。计数在每次调用开始时整次加一，
// 并在返回时恰好归入放行或拒绝之一。
func (s *ArgvScreen) Check(argv []string) (verdict Verdict, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.stats.Checks++
	defer func() {
		if err != nil {
			s.stats.Denied++
		} else {
			s.stats.Allowed++
		}
	}()

	if len(argv) == 0 {
		return Verdict{Index: 0}, ErrInvalidInput
	}

	normalized, normalizeErr := s.Normalize(argv[0])
	if normalizeErr != nil {
		return Verdict{Normalized: normalized, Index: 0}, normalizeErr
	}

	// 可执行名自身带元字符时直接拒绝，下标固定为 0。
	if strings.ContainsAny(normalized, argvScreenMetaChars) {
		return Verdict{Normalized: normalized, Index: 0}, ErrShellMetachar
	}

	specMaxArgs, registered := s.commands[normalized]
	if !registered {
		return Verdict{Normalized: normalized, Index: 0}, ErrCommandNotAllowed
	}

	maxArgs, maxArgLen := s.effectiveLimits()
	if specMaxArgs > 0 {
		maxArgs = specMaxArgs
	}

	// MaxArgs 统计 argv[0] 之后的参数个数；第一个超出上限的位置是 maxArgs+1。
	if len(argv)-1 > maxArgs {
		return Verdict{Normalized: normalized, Index: maxArgs + 1}, ErrArgQuota
	}

	// 长度检查先于元字符检查，按 argv 顺序返回第一个超长参数。
	for i := 1; i < len(argv); i++ {
		if len(argv[i]) > maxArgLen {
			return Verdict{Normalized: normalized, Index: i}, ErrArgQuota
		}
	}

	// 元字符检查：不转义、不替换，命中第一个参数即整体拒绝。
	for i := 1; i < len(argv); i++ {
		if strings.ContainsAny(argv[i], argvScreenMetaChars) {
			return Verdict{Normalized: normalized, Index: i}, ErrShellMetachar
		}
	}

	return Verdict{Normalized: normalized, Index: -1}, nil
}

// Snapshot 返回版本 1、按命令名排序的白名单快照。
func (s *ArgvScreen) Snapshot() (ScreenState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	commands := make([]CommandRecord, 0, len(s.commands))
	for name, maxArgs := range s.commands {
		commands = append(commands, CommandRecord{Name: name, MaxArgs: maxArgs})
	}
	sort.Slice(commands, func(i, j int) bool {
		return commands[i].Name < commands[j].Name
	})
	return ScreenState{Version: argvScreenStateVersion, Commands: commands}, nil
}

// Restore 只接受版本 1 的快照，并用完整重建的映射整体替换当前白名单。
func (s *ArgvScreen) Restore(state ScreenState) error {
	if state.Version != argvScreenStateVersion {
		return ErrStateMismatch
	}

	next := make(map[string]int, len(state.Commands))
	for _, record := range state.Commands {
		if !argvScreenValidCommandName(record.Name) || record.MaxArgs < 0 {
			return ErrInvalidInput
		}
		next[record.Name] = record.MaxArgs
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.commands = next
	return nil
}

// Stats 返回累计的裁决、放行与拒绝次数。
func (s *ArgvScreen) Stats() ScreenStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stats
}

// effectiveLimits 不加锁地计算生效上限，调用方必须持有 s.mu。
func (s *ArgvScreen) effectiveLimits() (maxArgs, maxArgLen int) {
	maxArgs = argvScreenDefaultMaxArgs
	if s.policy.MaxArgs > 0 {
		maxArgs = s.policy.MaxArgs
	}
	maxArgLen = argvScreenDefaultMaxLen
	if s.policy.MaxArgLen > 0 {
		maxArgLen = s.policy.MaxArgLen
	}
	return maxArgs, maxArgLen
}

// argvScreenValidCommandName 校验登记名：非空、不含斜杠、不含空白与元字符。
func argvScreenValidCommandName(name string) bool {
	if name == "" || strings.ContainsRune(name, '/') {
		return false
	}
	if strings.ContainsAny(name, argvScreenMetaChars) {
		return false
	}
	for _, r := range name {
		if r == 0 || unicode.IsSpace(r) {
			return false
		}
	}
	return true
}

// argvScreenArgNeedsShell 判断单个元素是否需要 shell 解释。
func argvScreenArgNeedsShell(arg string) bool {
	if strings.ContainsAny(arg, argvScreenMetaChars) ||
		strings.ContainsAny(arg, argvScreenShellExtraChars) {
		return true
	}
	for _, r := range arg {
		if unicode.IsSpace(r) {
			return true
		}
	}
	return false
}
