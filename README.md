构建机解包制品时，两个团队先后报告落盘目录出现不属于本包的路径：一个符号链接把读取方带出解压根，另一个包里的硬链接悄悄复制出目录副本，排查时还发现同名条目被覆盖后旧名字仍被别的链接引用。范围是 gsb/batch55-go-vuln-16 的 archive_link_topology.go，包名 task，核心类型 LinkTopology，负责在写入任何字节之前把整包链接拓扑解出来，给出每个条目的最终落点，或者在失败时给出类别与链路。Entry 是名字、类型、目标三个字段，四个类型分别是 Dir、File、Symlink、Hardlink，PlannedEntry 是求解后的计划项，LinkError 带类别、条目与链路。

条目由 Add(e Entry) error 逐条登记；整体求解走 Plan() ([]PlannedEntry, error)；只查单条用 Resolve(name string) (string, error)；Entries() []string、Count() int、Stats() TopologyStats 与 Root() string 给声明侧信息；Snapshot() (TopologyState, error) 与 Restore(state TopologyState) error 用于重启后复原声明。

要落地的行为：
1. 解压根必须是绝对路径，NewTopology 不做修补；Plan 与 Resolve 发现根不是绝对路径时返回 ErrInvalidRoot。
2. Add 校验名字：去掉两端空白后必须是非空的相对路径，绝对路径、任何上跳段、清洗后为空的名字都返回 ErrInvalidName；条目类型只接受四种枚举值，越界返回 ErrInvalidEntry；符号链接与硬链接的目标为空也返回 ErrInvalidEntry。
3. 声明允许出现重复名字，后声明覆盖前声明；Entries 按登记顺序返回去重后的名字，Count 与 Stats 按声明次数累计，Stats 还要分别给出四个类型的条数。
4. Plan 先收集全部声明，再按条目名升序逐个求解，全部成功才返回计划项；任何一项出错都返回空计划与对应错误，不能边解边写，也不能只给出部分计划。
5. 符号链接目标一律相对该链接条目自身所在目录解析，与解压根和进程工作目录无关：根下 d/link 写 ../x 时目标是根内路径，根层的 link 写 ../x 才跑到根外；目标写成绝对路径同样直接判为根外。
6. 解析结果出现上跳前缀说明跳出解压根，返回包装 ErrEscape 的 LinkError，Chain 从条目名排到逃逸目标，调用方要能拿到完整链路。
7. 符号链接可以指向包内另一个符号链接，按引用顺序追到最终落点；沿当前链条回到已访问条目返回 ErrLinkCycle，Chain 给出环上的条目名。
8. 硬链接只接受包内已声明、且最终类型为普通文件的条目；目标没有声明返回 ErrHardlinkDangling，目标是目录或符号链接返回 ErrHardlinkTarget，两种情况都不允许退化成复制一份普通文件。
9. 同名条目被后声明覆盖后，如果仍有硬链接或符号链接按这个名字引用，返回 ErrNameShadowed，计划长度必须为 0；没有其他条目引用时按后声明生效，计划里只保留一项。
10. Resolve 只查一个条目，名字不存在返回 ErrUnknownEntry，解析规则与 Plan 完全一致；Root 返回清洗后的解压根，Plan 失败时已登记的声明仍可读取。
11. Snapshot 固定版本 1，保存解压根与声明顺序；Restore 只接受版本 1，否则 ErrStateMismatch，恢复后 Plan 的每一项必须与快照前逐项一致。

两阶段与一致性：求解与落盘分离，Plan 成功之前不允许产生任何写入项；Add、Plan、Snapshot 之间互斥，求解过程中读到的声明必须来自同一时刻；快照与恢复要能在进程重启后复原同一套链接拓扑。

自查以 go test ./... 的 15 条用例全部通过为准，不得修改或跳过用例、不得按固定输入写死结论；并发与快照恢复自行验证；只做本地实现，只依赖标准库。

交付物是一张落点求解表：每个条目给出声明类型、解析后的绝对路径与所依赖的上游条目，另外附上失败样例里从条目名到逃逸目标的那条链。
