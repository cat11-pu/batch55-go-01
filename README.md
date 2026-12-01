版本上线前的最后一次体验服巡检，策划蹲在任务面板前把同一段主线反复走了四遍：有时面板只说条件不满足，有时列出一长串玩家根本补不了的东西，还有一次刚拿到的事实被算进了同一批，下游任务跟着白白解锁。范围是 gsb/batch55-go-game-20 的 quest_unlock_frontier.go，包名 task，核心类型 UnlockFrontier，围绕一棵由事实谓词组成的与或树求缺口前沿，并按批冻结本次解锁发放的事实。

条件树用 Predicate 表达，每个节点带 NodeID；PredKind 取 PredFact、PredAnd、PredOr、PredNot、PredRef 五种。事实叶子只填 Fact，与或节点至少两个子节点，引用节点填 Ref，取反节点只能包一个事实名。AddQuest(id string, root Predicate, grants []string) error 登记任务，Load(specs []QuestSpec) error 一次登记一组并整体生效，RemoveQuest(id string) error 与 QuestCount() int 维护任务表；事实侧用 SetFact(name string, on bool) error、ClearFact(name string) error 与 Facts() []string 读写。

需要落地的行为：
1. 登记或批量登记都在加载期把整张条件图走一遍：任务标识重复报 ErrDuplicateQuest；节点 NodeID 为空、与或节点子节点少于两个、取反节点还挂着子节点或引用，都报 ErrInvalidPredicate；引用指向不存在的节点或 quest: 前缀指向不存在的任务报 ErrUnknownRef。
2. 取反只允许套在事实叶子上，写成 not(and(...)) 或 not(or(...)) 的一律在加载期返回 ErrInvalidPredicate；取反的未知事实名是合法输入，事实集里没有它就视为成立。
3. 环检测在加载阶段对整张图做，不沿当前不满足的路径裁剪：被已满足的或兄弟遮住、求值永远走不到的分支里的环同样要挡住；环以 ErrCycle 返回，并带 CycleError.Path，路径按任务加节点名的全名给出，自引用至少出现两次。
4. 登记是原子的：AddQuest 与 Load 只要有一个节点不合法，整次调用不改动已有任务；Load 中途遇到重复标识同样整体回滚。
5. Advance() (FrontierReport, error) 使用进入调用时的事实快照求值所有任务：满足的任务进入 Unlocked，仍锁定的任务进入 Locked，每项带 Quest 与按事实名去重、字典序升序排列的 Gap。
6. 与节点把所有未满足子节点的缺口取并集再去重排序；或节点只在没有任何子节点满足时给出一支的缺口，取缺项最少的那支，缺项数并列时取 NodeID 字典序最小的子节点。
7. 解锁发放的事实不在本次求值里生效：Advance 只把新解锁任务的 grants 放进待写入队列并在 Granted 里回报，Commit() int 才把它们写进事实集并返回写入条数；下一批 Advance 才会看到这些事实。
8. 已经解锁过的任务不再重复发放；同一个事实被多个任务发放时只排队一次；Commit 之后待写入队列清空。
9. Report() FrontierReport 返回最近一批的副本，Gaps(questID string) ([]string, bool) 按当前事实重算单个任务的缺口，任务不存在时第二返回值为 false。
10. Snapshot() FrontierState 与 Restore(st FrontierState) error 要能跨重启带回任务树、事实、待写入队列、已解锁集合、批号与最近报告；版本不是 1 或内容自相矛盾时返回 ErrInvalidSnapshot，且失败不留半个状态。
11. Stats() FrontierStats 给出 Quests、Facts、Batches、Unlocked、Pending 五个读数，批号只随 Advance 递增。

硬约束：AddQuest、Load、SetFact、Advance、Commit、Snapshot 共用一把锁，登记校验与整表替换必须在同一个临界区完成；同一批求值只能看到进入时的事实，发放事实与求值结果分离；快照恢复后批号、待写入队列与已解锁集合必须与导出时一致。自查以 go test ./... 全量通过为准。

交付物是一张缺口前沿对照单：同一棵与或树在三组事实集下的 Unlocked、逐任务 Gap 与 Granted，外加一次同批 Advance 之后的 Pending 条数与下一批才出现的解锁项。
