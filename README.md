点播转码集群的片尾质量告警总在最后两秒冒出来：解码端连续报缓冲见底，码率报表却显示整段都没超目标。把日志按帧摊开才看清，卡顿都发生在满度掉到下限之后的几帧，而控制器此前一直按基准档输出。范围是 gsb/batch55-go-av-07 的 vbv_budget_controller.go，包名 task，控制器类型 VbvBudgetController。

控制器的调用顺序是 NewVbvBudgetController(cfg VbvConfig) 校验 Capacity、TargetPerFrame、Lookahead、BaseQ、MaxQ、LowerBound、InitialFullness；SetForecast 登记未来几帧的预测产出，Project 返回投影满度序列，NextQ 给出下一帧档位；Push 记录本帧实际产出并推进，MarkEnd 切排空，Fullness、FrameIndex、Draining 供查询；Snapshot、Restore、Stats、Reset 收尾。

需要落地的行为：
1. 配置校验：Capacity、TargetPerFrame、Lookahead 必须为正，BaseQ 落在 1 到 51，MaxQ 不小于 BaseQ 且不超过 63，LowerBound 落在零到 Capacity 之间，InitialFullness 落在零到 Capacity 之间，否则返回 ErrInvalidConfig。
2. 初始满度等于 InitialFullness，帧序号为零，未进入排空，NextQ 返回 BaseQ。
3. 正常推进时满度按“当前满度加每帧目标再减本帧实际产出”变化；结果低于零时钳到零并累计下溢次数，高于容量时钳到容量并累计上溢次数。
4. SetForecast 的序列长度不得超过 Lookahead，任一预测值不得为负，否则返回 ErrInvalidInput；合法登记后 Project 逐点给出投影满度，每点都按目标与预测推进。
5. 前瞻窗口内任一投影位置跌破 LowerBound 或超过 Capacity 时，NextQ 必须在当前帧就把档位抬高一档，上限为 MaxQ；窗口内所有位置都安全时返回 BaseQ。
6. MarkEnd 是幂等的，只累计一次排空标记；进入排空后每帧仍推进帧号并累计收尾帧数，但满度只按排空规则下降，不得再按目标码率回填。
7. 排空模式下的 Project 每点只减去每帧目标，不减预测产出；正常模式仍按目标与预测推进，两种模式的投影结果不得混用。
8. SetTarget 只接受正整数，否则返回 ErrInvalidInput；生效后下一次 Push 按新目标结算。
9. 每个投影点都要参与风险判断，不能只看当前满度；预测序列清空后 Project 返回空切片，NextQ 回到 BaseQ。
10. 快照带版本号 1、配置、满度、预测、帧号、排空标志与计数；Restore 只接受版本 1 且配置逐字段一致的快照，否则返回 ErrSnapshotMismatch，恢复后投影与档位必须与中断前一致。
11. Push、SetForecast、NextQ、MarkEnd、Project 之间互斥，档位建议与满度推进不能交错；Reset 回到初始满度、清空预测与计数，并退出排空状态。

硬约束：容量与下限是两条硬边界，投影越界必须提前一档响应；满度推进与档位查询必须原子，不能出现读到半更新状态的帧；满度、预测与计数要能通过快照跨进程延续。

交付物是片尾两秒的档位与满度对账：一次预测 1000 的下一帧档位、排空标记后两帧的满度数值，以及同一预测序列在 Project 里的三个投影点。
