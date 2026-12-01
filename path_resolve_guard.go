package task

import (
	"errors"
	"path"
	"sort"
	"strings"
	"sync"
)

var (
	// ErrInvalidInput 表示参数为空或取值不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrInvalidPath 表示路径为空或不合法。
	ErrInvalidPath = errors.New("invalid path")
	// ErrEscape 表示解析结果越出根目录。
	ErrEscape = errors.New("path escapes root")
	// ErrNotFound 表示路径或父目录不存在。
	ErrNotFound = errors.New("path not found")
	// ErrNotDir 表示中间路径不是目录。
	ErrNotDir = errors.New("not a directory")
	// ErrSymlinkDenied 表示当前选项禁止符号链接。
	ErrSymlinkDenied = errors.New("symlink denied")
	// ErrMagicLink 表示当前选项拒绝 magic link。
	ErrMagicLink = errors.New("magic link denied")
	// ErrTooManyLinks 表示符号链接展开次数超过上限。
	ErrTooManyLinks = errors.New("too many symlinks")
	// ErrDuplicateNode 表示同路径节点已经登记。
	ErrDuplicateNode = errors.New("duplicate node")
	// ErrHasChildren 表示目录还有子节点，不能直接移除。
	ErrHasChildren = errors.New("directory has children")
)

// ResolveFlags 是解析选项位集合。
type ResolveFlags uint32

const (
	// FlagBeneath 表示结果必须留在根目录之下。
	FlagBeneath ResolveFlags = 1 << iota
	// FlagNoSymlinks 表示任意符号链接都要拒绝。
	FlagNoSymlinks
	// FlagNoMagiclinks 表示拒绝 magic link。
	FlagNoMagiclinks
)

// NodeKind 是虚拟节点的类型。
type NodeKind string

const (
	// KindDir 是目录。
	KindDir NodeKind = "dir"
	// KindFile 是普通文件。
	KindFile NodeKind = "file"
	// KindSymlink 是符号链接。
	KindSymlink NodeKind = "symlink"
)

const (
	// guardStateVersion 是 Snapshot/Restore 支持的状态版本。
	guardStateVersion = 1
	// defaultMaxLinks 是 MaxLinks 非正数时使用的展开上限。
	defaultMaxLinks = 8
)

// GuardConfig 是解析器的上限配置。
type GuardConfig struct {
	MaxLinks int
}

// FsNode 是一个虚拟文件系统节点。
type FsNode struct {
	Path   string
	Inode  uint64
	Kind   NodeKind
	Target string
	Magic  bool
}

// ResolveResult 是一次解析的结果。
type ResolveResult struct {
	Path    string
	Inode   uint64
	Flags   ResolveFlags
	Links   int
	Clamped bool
}

// GuardStats 汇总解析与拒绝计数。
type GuardStats struct {
	Resolves      int
	Escapes       int
	SymlinkDenied int
	MagicDenied   int
	TooManyLinks  int
	NotFound      int
	NotDir        int
	Clamps        int
}

// GuardState 是版本 1 的节点表快照。
type GuardState struct {
	Version int
	Root    string
	Nodes   []FsNode
	Stats   GuardStats
}

// ResolveBeneathGuard 在根约束下解析相对路径。
type ResolveBeneathGuard struct {
	mu       sync.Mutex
	root     string
	maxLinks int
	nodes    map[string]FsNode
	stats    GuardStats
}

// NewResolveBeneathGuard 创建一个根约束解析器。
func NewResolveBeneathGuard(root string, cfg GuardConfig) *ResolveBeneathGuard {
	maxLinks := cfg.MaxLinks
	if maxLinks <= 0 {
		maxLinks = defaultMaxLinks
	}
	return &ResolveBeneathGuard{
		root:     path.Clean(root),
		maxLinks: maxLinks,
		nodes:    make(map[string]FsNode),
	}
}

// Root 返回规范化后的根路径。
func (g *ResolveBeneathGuard) Root() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.root
}

// AddDir 登记一个目录节点。
func (g *ResolveBeneathGuard) AddDir(path string, inode uint64) error {
	return g.addNode(path, "", KindDir, false, inode)
}

// AddFile 登记一个文件节点。
func (g *ResolveBeneathGuard) AddFile(path string, inode uint64) error {
	return g.addNode(path, "", KindFile, false, inode)
}

// AddSymlink 登记一个符号链接节点。
func (g *ResolveBeneathGuard) AddSymlink(path string, target string, inode uint64) error {
	return g.addNode(path, target, KindSymlink, false, inode)
}

// AddMagicLink 登记一个 magic link 节点。
func (g *ResolveBeneathGuard) AddMagicLink(path string, target string, inode uint64) error {
	return g.addNode(path, target, KindSymlink, true, inode)
}

// Remove 移除一个没有子节点的节点。
func (g *ResolveBeneathGuard) Remove(rawPath string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	key := nodeKey(g.root, rawPath)
	if key == g.root {
		return ErrInvalidInput
	}
	if _, ok := g.nodes[key]; !ok {
		return ErrNotFound
	}
	for childKey := range g.nodes {
		if strings.HasPrefix(childKey, key+"/") {
			return ErrHasChildren
		}
	}
	delete(g.nodes, key)
	return nil
}

// Lookup 按字面路径查询节点，不展开符号链接。
func (g *ResolveBeneathGuard) Lookup(rawPath string) (FsNode, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	node, ok := g.nodes[nodeKey(g.root, rawPath)]
	return node, ok
}

// Resolve 在根约束下解析路径。
func (g *ResolveBeneathGuard) Resolve(rawPath string, flags ResolveFlags) (ResolveResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.stats.Resolves++

	if rawPath == "" {
		return ResolveResult{Flags: flags}, ErrInvalidPath
	}

	result := ResolveResult{Flags: flags}
	clamped := false
	links := 0

	cur := g.root
	queue := splitComponents(rawPath)
	if path.IsAbs(rawPath) {
		cleaned := path.Clean(rawPath)
		if !pathWithinRoot(g.root, cleaned) {
			g.stats.Escapes++
			return result, ErrEscape
		}
		cur = "/"
		queue = splitComponents(cleaned)
	}

	head := 0
	for head < len(queue) {
		component := queue[head]
		head++

		switch component {
		case ".":
			continue
		case "..":
			if cur == g.root {
				// 已退到根自身：继续出现的 .. 钳制在根，不报错也不越界。
				clamped = true
				g.stats.Clamps++
			} else {
				cur = path.Dir(cur)
			}
			continue
		}

		next := path.Join(cur, component)
		node, ok := g.nodes[next]
		if !ok {
			g.stats.NotFound++
			result.Links = links
			result.Clamped = clamped
			return result, ErrNotFound
		}

		if node.Kind == KindSymlink {
			if flags&FlagNoSymlinks != 0 {
				g.stats.SymlinkDenied++
				result.Links = links
				result.Clamped = clamped
				return result, ErrSymlinkDenied
			}
			if node.Magic && flags&FlagNoMagiclinks != 0 {
				g.stats.MagicDenied++
				result.Links = links
				result.Clamped = clamped
				return result, ErrMagicLink
			}
			if links >= g.maxLinks {
				g.stats.TooManyLinks++
				result.Links = links
				result.Clamped = clamped
				return result, ErrTooManyLinks
			}
			links++

			// 用链接目标替换当前分量，链接之后的原始分量继续参与解析。
			targetComponents := splitComponents(node.Target)
			remaining := queue[head:]
			merged := make([]string, 0, len(targetComponents)+len(remaining))
			merged = append(merged, targetComponents...)
			merged = append(merged, remaining...)
			queue = merged
			head = 0

			if path.IsAbs(node.Target) {
				if flags&FlagBeneath != 0 {
					// BENEATH 下绝对目标一律判逃逸，不依赖字符串前缀或清理结果。
					g.stats.Escapes++
					result.Links = links
					result.Clamped = clamped
					return result, ErrEscape
				}
				cur = "/"
			} else {
				// 相对目标从链接所在目录起算，目标内的 .. 走同一套根钳制规则。
				cur = path.Dir(next)
			}
			continue
		}

		hasRemaining := head < len(queue)
		if node.Kind == KindFile && hasRemaining {
			g.stats.NotDir++
			result.Links = links
			result.Clamped = clamped
			return result, ErrNotDir
		}
		if node.Kind == KindDir {
			cur = next
		}
		if !hasRemaining {
			result.Path = next
			result.Inode = node.Inode
			result.Links = links
			result.Clamped = clamped
			return result, nil
		}
	}

	// 只剩 "." 等空分量时，落点为当前目录（例如 Resolve(".") 命中根节点）。
	finalNode, ok := g.nodes[cur]
	if !ok {
		g.stats.NotFound++
		result.Links = links
		result.Clamped = clamped
		return result, ErrNotFound
	}
	result.Path = cur
	result.Inode = finalNode.Inode
	result.Links = links
	result.Clamped = clamped
	return result, nil
}

// InodeCount 返回已登记节点数。
func (g *ResolveBeneathGuard) InodeCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.nodes)
}

// Stats 返回解析与拒绝计数。
func (g *ResolveBeneathGuard) Stats() GuardStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.stats
}

// ResetStats 清零计数。
func (g *ResolveBeneathGuard) ResetStats() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.stats = GuardStats{}
}

// Snapshot 输出版本 1 的节点表快照。
func (g *ResolveBeneathGuard) Snapshot() (GuardState, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	nodes := make([]FsNode, 0, len(g.nodes))
	for _, node := range g.nodes {
		nodes = append(nodes, node)
	}
	sort.Slice(nodes, func(i, j int) bool {
		return nodes[i].Path < nodes[j].Path
	})

	return GuardState{
		Version: guardStateVersion,
		Root:    g.root,
		Nodes:   nodes,
		Stats:   g.stats,
	}, nil
}

// Restore 从版本 1 的快照恢复。
func (g *ResolveBeneathGuard) Restore(state GuardState) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if state.Version != guardStateVersion {
		return ErrInvalidInput
	}

	nodes := make(map[string]FsNode, len(state.Nodes))
	for _, node := range state.Nodes {
		if node.Path == "" {
			continue
		}
		node.Path = path.Clean(node.Path)
		nodes[node.Path] = node
	}

	g.nodes = nodes
	if state.Root != "" {
		g.root = path.Clean(state.Root)
	}
	g.stats = state.Stats
	return nil
}

// addNode 在持锁状态下登记一个虚拟节点，并统一执行入参与父子关系校验。
func (g *ResolveBeneathGuard) addNode(rawPath, target string, kind NodeKind, magic bool, inode uint64) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if inode == 0 {
		return ErrInvalidInput
	}
	if rawPath == "" {
		return ErrInvalidInput
	}
	if magic && !path.IsAbs(target) {
		return ErrInvalidInput
	}

	key := nodeKey(g.root, rawPath)
	if _, exists := g.nodes[key]; exists {
		return ErrDuplicateNode
	}

	// 守卫根节点是整棵虚拟树的锚点，不要求表中存在其父目录。
	if key != g.root {
		parentKey := path.Dir(key)
		// 绝对命名空间的根 "/" 始终是隐含目录，顶级节点（如 /proc）可直接登记。
		if parentKey != "/" {
			parent, ok := g.nodes[parentKey]
			if !ok {
				return ErrNotFound
			}
			if parent.Kind != KindDir {
				return ErrNotDir
			}
		}
	}

	g.nodes[key] = FsNode{
		Path:   key,
		Inode:  inode,
		Kind:   kind,
		Target: target,
		Magic:  magic,
	}
	return nil
}

// nodeKey 把登记/查询路径规范化为节点表键；相对路径锚定到守卫根。
func nodeKey(root, rawPath string) string {
	if path.IsAbs(rawPath) {
		return path.Clean(rawPath)
	}
	return path.Join(root, rawPath)
}

// pathWithinRoot 判断规范化后的绝对路径是否落在根之下。
func pathWithinRoot(root, target string) bool {
	if root == "/" {
		return path.IsAbs(target)
	}
	return target == root || strings.HasPrefix(target, root+"/")
}

// splitComponents 把路径切分为分量，丢弃空段；"." 与 ".." 保留给解析循环处理。
func splitComponents(rawPath string) []string {
	parts := strings.Split(rawPath, "/")
	components := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			continue
		}
		components = append(components, part)
	}
	return components
}
