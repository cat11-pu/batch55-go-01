游戏内节日活动上线第二天，两个限时商店在同一个界面抢着弹窗，运营把结束时间改成本地时区后，跨零点的活动在服务器上多活了一整天，玩家投诉把客服电话打爆。值班同学先怀疑是客户端缓存，换了两台机器复现后才发现同一个活动在两台服务器上的窗口算得不一样。范围是 gsb/batch55-go-game-06 的 live_event_calendar.go，包名 task，核心类型 EventCalendar，按服务器时间维护活动窗口、互斥组、优先级抢占与撤档，构造入口是 NewEventCalendar() (*EventCalendar, error)，所有判定都以调用方传入的时刻为准。

1. Schedule(spec EventSpec) error 要求 EventID 与 GroupID 非空、Priority 不小于零、Start 不是零值且早于 End，否则返回 ErrInvalidInput；同一个 EventID 重复排期返回 ErrDuplicateEvent。

2. 活动窗口是左闭右开区间，查询时刻正好等于 End 时活动已经关闭，只有从 Start 起、End 之前的那一段算生效。

3. 同一互斥组里同优先级的两个活动窗口重叠时，后提交的返回 ErrConflict，错误信息里要带出已经存在的活动标识，新活动不写入。

4. 同组不同优先级允许重叠，生效的只有优先级最高的那个，低优先级活动在窗口内被挂起而不是结束。

5. ActiveAt(now time.Time) ([]Event, error) 每个互斥组只返回一个当前生效活动，结果按组标识升序、同组再按活动标识升序。

6. StateAt(eventID string, now time.Time) (EventState, error) 给出 scheduled、active、suspended、ended 四种状态之一，没有登记的活动返回 ErrUnknownEvent。

7. 高优先级活动结束时，被挂起的低优先级活动按它原来的 End 继续，不补回被抢占的时长，End 在排期之后不再改写。

8. Cancel(eventID string) error 把活动整条撤下，之后 Get 返回 false、StateAt 返回 ErrUnknownEvent，重复撤档与撤不存在的活动都返回 ErrUnknownEvent。

9. List() []Event 按 Start 升序、同一时刻按 EventID 升序；Upcoming(from, to time.Time) ([]Event, error) 只取 Start 落在左闭右开区间内的活动，from 不早于 to 返回 ErrInvalidInput；Count() 报告当前条数。

10. Snapshot() CalendarSnapshot 的 Version 固定为 1，活动按 EventID 升序；Restore(snap CalendarSnapshot) error 拒绝版本不符、空标识、负优先级、Start 不早于 End、重复标识以及同组同优先级重叠，失败时旧日历保持原样。

硬约束：所有时间比较只用传入的时刻，不读系统时钟，避免玩家本地时区差异让同一个活动一会儿开一会儿关；优先级抢占与挂起恢复要在同一个临界区完成，查询不能看到抢占进行到一半的组；快照要能跨重启把窗口、优先级与互斥组原样带回，恢复失败不产生半份日历。

跑 go test ./... 时全部用例必须通过，测试文件不得改动、跳过或按固定时刻写死；只做本地实现且只用标准库，跨时区与快照恢复自行补验。

需要一页时间轴：同一互斥组里抢占前后各时刻的生效活动、被挂起活动恢复后的结束时刻，以及一次同组同优先级排期的冲突返回与写入结果。
