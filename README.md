上传解包服务上线后连出两起事故：一次是包里的绝对符号链接把文件写到了根目录外的临时区，审计里只留下一条越权写入记录；另一次是相对路径里连写多个 `..` 被当成越界直接拒绝，正常升级包也被卡住，值班同学只能先把解包服务降级成白名单模式，发布窗口因此推迟。范围是 gsb/batch55-go-sys-13 的 path_resolve_guard.go，包名 task，核心类型 ResolveBeneathGuard，在指定根下解析相对路径并给出最终 inode 与命中选项，错误用导出的 Err 变量区分。

需要落地 11 条行为：

1. NewResolveBeneathGuard(root string, cfg GuardConfig) 规范化根路径，Root() 返回规范化结果；MaxLinks 控制符号链接展开次数，小于等于零时按 8 处理。
2. AddDir(path, inode)、AddFile(path, inode)、AddSymlink(path, target, inode)、AddMagicLink(path, target, inode) 登记虚拟节点；inode 为 0 返回 ErrInvalidInput，同路径重复返回 ErrDuplicateNode，父目录不存在返回 ErrNotFound，父节点不是目录返回 ErrNotDir。
3. Lookup(path) 按字面路径返回节点、不展开链接；Remove(path) 删除没有子节点的节点，根节点不可删除并返回 ErrInvalidInput，目录仍有子节点返回 ErrHasChildren。
4. Resolve(path, flags) 返回 ResolveResult：最终路径、inode、传入的 flags、链接展开次数 Links 与是否发生根钳制 Clamped；空路径返回 ErrInvalidPath。
5. 相对路径以根为起点，绝对路径必须落在根之下，否则返回 ErrEscape；中间路径不存在返回 ErrNotFound，普通文件后面还有分量返回 ErrNotDir。
6. `..` 回溯到根之后继续出现时钳制在根自身，不报错也不越界，Clamped 置真并让 Clamps 加一；符号链接目标里的 `..` 仍按目标所在位置计算，不能回退到链接起点之外的位置。
7. 符号链接按目标重新定位：相对目标从链接所在目录起算；绝对目标在 FlagBeneath 下一律判逃逸，即使目标字符串以根路径开头、清理之后实际落到根外也一样。
8. FlagNoSymlinks 下任意符号链接都拒绝，包括指向根内的链接，返回 ErrSymlinkDenied；FlagNoMagiclinks 下 magic link 返回 ErrMagicLink，两者的错误码必须与逃逸区分开。
9. magic link 的 target 必须是绝对路径，否则登记时返回 ErrInvalidInput；链接展开次数超过 MaxLinks 返回 ErrTooManyLinks，并让对应计数加一。
10. Stats() 汇总 Resolves、Escapes、SymlinkDenied、MagicDenied、TooManyLinks、NotFound、NotDir、Clamps 八项计数；ResetStats() 清零；InodeCount() 返回已登记节点数。
11. Snapshot() (GuardState, error) 输出版本 1 的根、节点表与计数，Restore(state GuardState) 只接受版本 1，其余返回 ErrInvalidInput；恢复后 Resolve 的结果、错误码与统计必须与快照前一致。

硬约束：登记、查询、解析与删除在同一把锁下完成，并发解析不能看到只写入一半的节点表；链接展开次数有硬上限，超限必须终止而不是继续递归；根、节点表与全部计数要能通过 Snapshot/Restore 跨重启延续。自查以 go test ./... 全量通过为准。

交付物是一份路径解析判定表：a/../../x 的最终路径与钳制标记、以根路径开头的绝对链接在 BENEATH 下的错误码，以及 NO_SYMLINKS 下根内链接的拒绝结果。

## 运行

```bash
go test ./... -count=1
```
