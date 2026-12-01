竞技场的复盘中段，解说把同一段录像来回拖了三遍：一名法师连吃两次昏迷之后，第三次只被压了不到半秒，弹幕立刻有人说递减坏了；换到另一场，同一个人先被定身又被恐惧，两种控制像共用了一条链，后吃的那种按前一种的档位结算。战斗数值组按 tick 重放事件流，又发现客户端补发的同一批事件把档位推到了不该到的位置，同一份快照恢复后重放的结果还和第一次对不上。

范围是 gsb/batch55-go-game-09 的 control_tick_arbiter.go，包名 task，核心类型 ControlArbiter，负责按整数 tick 结算三条控制链的档位、剩余时长与续窗刻度，构造入口是 NewControlArbiter(cfg ControlConfig) (*ControlArbiter, error)。

1. 配置里的 StunBase、RootBase、FearBase 与 WindowTicks 必须为正，任何一项不满足都返回 ErrInvalidConfig；BaseDuration(cat ControlCategory, tier int) int 按类别与档位给基础时长，第一档就是该类的 base，每升一档右移一位，第四档起为 0。

2. Submit(events []ControlEvent) ([]ControlResult, error) 先把事件按 Tick 升序、同 tick 再按 Seq 升序排好，再逐条结算，返回顺序与排好后的顺序一致；Tick 为负、Seq 不大于零、Target 为空、类别不在三类之内或结果枚举越界时整批返回 ErrInvalidEvent，一条都不写入。

3. 每条事件只推进自己那一类：同一目标上的昏迷、定身、恐惧各算各的档，第一次尝试落在第一档，定身与恐惧的 base 各用各的。

4. 距上次尝试不足 WindowTicks 的尝试继续升档，最多到第四档；间隔满 WindowTicks 的尝试从第一档重新开始。

5. 真正生效的尝试按档位折算时长，到期 tick 等于本次 tick 加时长；同类控制还在身上时按到期 tick 比较，保留更晚的那一个，不能拿本次时长直接覆盖。

6. 被抵抗或被免疫的尝试不给时长，但要推进档位、把续窗刻度更新到本次 tick 加 WindowTicks，下一次尝试按续窗而不是按上次时长判断。

7. 第四档是免疫档：不再产生时长，也不能把已有的到期 tick 改小；免疫档上的尝试照样续窗。

8. Status(target string, cat ControlCategory, tick int) (ControlStatus, bool) 返回档位、到期 tick、剩余 tick、上次尝试 tick 与续窗结束 tick，剩余只按传入的查询 tick 计算，过期给零；从未记录过的目标或类别返回 false。

9. Active(target string, tick int) []ControlStatus 只列出到期 tick 大于查询 tick 的类别，顺序固定为昏迷、定身、恐惧。

10. 同一序号在整条时间线上只生效一次：重复序号的事件在结果里标 Ignored，档位、到期 tick 与生效计数都不动，同批其余事件照常结算。

11. Snapshot() ([]byte, error) 要把每个目标的每类档位、上次尝试 tick、续窗刻度与到期 tick 一并带上，Restore 之后 Status 与 Digest() 都要和快照前一致；从快照恢复再重放同一批事件，摘要必须与第一次逐字相同。

硬约束：档位、上次尝试 tick、续窗刻度与到期 tick 必须在同一把锁里成组读写，一次 Submit 内的多条事件按序推进，不能出现一半事件已升档、一半还读旧档的中间态；重复序号的幂等要覆盖跨批提交，快照恢复只能整体替换状态，失败时旧状态原样保留；tick 全用整数，不读系统时钟也不做浮点折算。

一切以 go test ./... 的结果为准，用例不得修改、跳过或按固定 tick 写死；只做本地实现且只用标准库，跨批重复序号与快照重放要自行补验。交付物是三张对照：t=0、120、240 三次昏迷的时长与档位，t=100 抵抗后 t=110 再昏迷的时长，以及快照前后与重放后的摘要值。
