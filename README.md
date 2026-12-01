潜行队打副本时，一名玩家发现盗贼明明在营地外二十码蹲着，引到战斗的守卫隔着半个屏幕就冲了过来；另一场里贼先手偷袭被闪避，潜行却当场破了，团长在语音里骂了半分钟。负责数值的同事把战斗日志翻出来，按等级差和伤害事件重新对了一遍，发现探测、破隐和冷却三处判定各用了不同的时间口径。范围是 gsb/batch55-go-game-08 的 stealth_detection_guard.go，包名 task，核心类型 StealthGuard，管潜行状态、探测半径、伤害事件与重新潜行冷却，构造入口是 NewStealthGuard(cfg StealthConfig) (*StealthGuard, error)。

1. 配置里的 BaseRadius、LevelGap 与 ReStealthCooldown 必须为正，RadiusMultiplier 要大于 1，MoveMultiplier 落在 0 与 1 之间，任何一项不满足都返回 ErrInvalidInput。

2. EnterStealth(now time.Time) error 在战斗中返回 ErrInCombat，冷却没走完返回 ErrCooldown，已经在潜行时按幂等处理返回 nil。

3. ExitStealth(reason string) error 对不在潜行的目标返回 ErrNotStealthed；Stealthed() 报告状态，SpeedMultiplier() 在潜行时返回配置里的移动倍率，否则返回 1。

4. DetectionRadius(observerLevel, targetLevel int) float64 先给基础半径，观察者比目标高出 LevelGap 级及以上时再乘 RadiusMultiplier，等级差不够就用基础半径。

5. CanDetect(observerLevel, targetLevel int, distance float64) bool 在目标没有潜行时恒为真；目标潜行时，距离不超过当前探测半径才算被发现。

6. ApplyDamage(damage int, now time.Time) error 只在真正造成伤害时解除潜行，未命中或被闪避的零伤害不能解除。

7. ApplyDamage 在目标本来就没有潜行时直接返回 nil，不改变任何状态。

8. EnterCombat(now time.Time) error 让目标进入战斗并立刻解除潜行，战斗中不允许再进入潜行。

9. ExitCombat(now time.Time) error 结束战斗，并以传入的服务器时间起算重新潜行冷却，冷却未走完时 EnterStealth 返回 ErrCooldown。

10. CooldownRemaining(now time.Time) time.Duration 按服务器时间算剩余冷却，离线期间照常走完，登录后按真实剩余时间判定。

11. Snapshot() StealthSnapshot 的 Version 固定为 1，带上潜行、战斗与冷却截止时刻；Restore(snap StealthSnapshot) error 拒绝版本不符以及同时潜行又在战斗的组合，失败时旧状态保持原样。

硬约束：潜行状态、冷却截止时刻与战斗标记必须在同一个临界区里读写，探测判定不能读到只更新了一半的状态；探测半径与伤害判定用的状态要成对返回，不能出现已经破隐但半径还按潜行算的中间态；冷却只认传入的服务器时间，不按在线时长也不读系统时钟；快照跨重启恢复后，冷却要继续按真实时间走完。

最后以 go test ./... 全量通过为准，用例不得修改、跳过或按固定坐标写死；只做本地实现且只用标准库，在线与离线切换自行补验。

结果按三组数据给：一次零伤害攻击前后潜行状态的对照、等级差三与等级差二两种观察者拿到的探测半径，以及战斗结束后冷却在服务器时间推进前后的剩余值。
