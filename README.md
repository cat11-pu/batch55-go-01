团队副本打到第三阶段，指挥在地图上插的集合点被队员的十几个个人标记压得看不见，二十分钟前就该消失的旧图钉还挂在原地，队长删不掉别人插的标记，只能眼睁睁看着整张战术图变成一片糊。范围是 gsb/batch55-go-game-13 的 map_pin_registry.go，包名 task，核心类型 PinRegistry，负责把个人图钉与队伍共享图钉分成两个池子登记，并处理可见性、删除权限、转共享与按创建时刻过期。

公开接口：NewPinRegistry(cfg PinConfig) (*PinRegistry, error)；RegisterTeam(teamID, captainID string) error；Place(spec PinSpec) error；Delete(pinID, playerID string) error；Visible(teamID, playerID string, now time.Time) ([]Pin, error)；Share(pinID, playerID string) error；Sweep(now time.Time) int；Get(pinID string) (Pin, bool)；Count(playerID string) PinCount；Snapshot() PinSnapshot；Restore(snap PinSnapshot) error。PinConfig 的三个字段是 PersonalLimit、SharedLimit、SharedTTL，PinSpec 带 PinID、PlayerID、TeamID、Label、Kind、CreatedAt，Kind 只能是 personal 或 shared。

图钉规则：

1. 构造时 PersonalLimit、SharedLimit、SharedTTL 都必须大于 0，否则返回 ErrInvalidInput。
2. RegisterTeam 要求 teamID 与 captainID 非空，重复登记同一支队伍返回 ErrDuplicateTeam。
3. Place 要求 PinID、PlayerID、TeamID 非空，Kind 只能是 personal 或 shared，CreatedAt 不能是零值；队伍没有登记返回 ErrUnknownTeam，标识重复返回 ErrDuplicatePin。
4. 个人池与共享池按玩家分别计数：个人图钉达到 PersonalLimit 返回 ErrPersonalLimit，共享图钉达到 SharedLimit 返回 ErrSharedLimit；两个池子互不影响，任何一侧满额都不能挤掉已有图钉。
5. Visible 返回调用者自己的个人图钉，加上指定队伍里未过期的共享图钉，按创建时刻升序排列，同一时刻按标识升序；队伍不存在返回 ErrUnknownTeam。
6. 共享图钉的过期时刻固定为创建时刻加上 SharedTTL，查看、重复查询和转共享都不重新计时，过期后既不可见也不能被继续引用。
7. Delete 的权限按类型分开：个人图钉只有创建者能删；共享图钉创建者或该队队长能删；其余玩家一律 ErrNoPermission，图钉保持原样。
8. Share 只有创建者本人可以调用，把个人图钉原地转为共享；已经是共享返回 ErrAlreadyShared，共享池已满返回 ErrSharedLimit。
9. Sweep 删除所有在 now 时刻已经到期或正好到期的共享图钉并返回清理数量，个人图钉不参与清理，永远不会被扫掉。
10. Get 对未登记标识返回 false；Count 返回个人与共享的已用数量；Snapshot 的 Version 固定为 1、队伍与图钉都按标识升序；Restore 拒绝版本不符、空标识、非法 Kind、未登记队伍、重复标识与零创建时刻，失败时旧登记表保持不变。

硬约束：过期判定一律使用调用方传入的 now，不读系统时钟，避免两台机器时间不一致时同一枚图钉一会儿可见一会儿不可见；分池限额与删除权限是两套独立判定，限额只看对应池子的占用数，权限只看创建者与队长身份，不能互相顶替；Place、Delete、Share、Sweep 之间互斥，图钉集合与计数必须来自同一时刻；快照要能跨重启把队伍、队长与图钉原样带回，恢复失败不产生半套状态。自查以 go test ./... 全量通过为准。

需要核对图钉分池的三组对照：个人池与共享池各自占满时的放置结果、队长与队员删除同一枚共享图钉的两种判定，以及同一枚共享图钉在过期前后的可见数量。
