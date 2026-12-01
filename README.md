网络会议服务在多机房上线两周后收到一类互相矛盾的投诉：五人会议里有人说按下静音后自己反而听见回声，也有人说断线重连进来先听见一段旧音量，过几秒才恢复。两件事故都指向按听者维度做 N-1 混音的账本：静音和增益一直被直接作用在最终混音上，没有按贡献记录变更。范围是 gsb/batch55-go-av-02 的 mix_minus_feeder.go，包名 task，核心类型 MixMinusFeeder，负责登记参会者、维护每路贡献的增益与静音、按听者渲染一块 N-1 混音，并在离线重连时按账本补齐变更。

公开接口：NewMixMinusFeeder(cfg RoomConfig) *MixMinusFeeder；Register(id string) error；Leave(id string) error；Reconnect(id string, carried ContributionState) ([]LedgerEntry, error)；SetGain(id string, gainDB float64) error；SetMute(id string, muted bool) error；Submit(id string, block []float64) error；Render(listener string) ([]float64, error)；Participant(id string) (Participant, bool)；Ledger(id string, sinceVersion int) ([]LedgerEntry, error)；Version(id string) int；Room() (used, capacity int)；Snapshot() RoomSnapshot；Restore(snap RoomSnapshot) error；Stats() MixStats。RoomConfig 带 Capacity 与 BlockSize；ContributionState 带 Versions、Gains、Muted 三张按参会者标识索引的表。

需要落地的行为：
1. Register 的空标识返回 ErrInvalidInput，重复登记返回 ErrDuplicateParticipant，Capacity 或 BlockSize 非正返回 ErrInvalidConfig；成功登记计入 Stats.Registers，新的一路增益 0 dB、未静音、在线、版本 0。
2. 房间容量按已登记人数计算，满员后再登记返回 ErrRoomFull，且现有参会者的贡献账本、已提交块与版本一律保持原样，不得为腾位置驱逐旧参会者。
3. SetGain 只接受 [-96, 24] 区间内的有限数值，越界或 NaN 返回 ErrInvalidGain；未知参会者返回 ErrUnknownParticipant；成功时该路版本加一，并追加一条 kind 为 gain 的账本条目。
4. SetMute 同值重复调用是幂等的：不加版本也不写账本；值变化才加版本并追加 kind 为 mute 的账本条目。Ledger 按版本递增返回指定版本之后的条目。
5. Submit 要求参会者在线且块长等于 BlockSize，离线返回 ErrOffline，长度不符返回 ErrInvalidBlock；从未提交过的路在渲染里按零贡献处理，不影响其他路。
6. Render 返回 BlockSize 长的块，按登记顺序累加除听者本人之外所有在线且未静音的路；未知听者返回 ErrUnknownParticipant，渲染次数计入 Stats.Renders。
7. 增益按 10^(dB/20) 折算成线性幅度再乘到该路样本上；静音的路整段不参与累加，不能先把混音算出来再把结果块清零。
8. 听者把自己静音时，只影响其他听者收到的 N-1，让别人那边少掉这一路；该听者自己收到的 N-1 仍然等于其余各路贡献之和。
9. Leave 只把参会者置为离线，账本与已提交块全部保留；离线期间的 Submit 返回 ErrOffline，渲染时该路不再贡献，重新上线前也不会被算进去。
10. Reconnect 要求参会者当前处于离线状态，携带版本超前返回 ErrInvalidVersion；携带版本落后时先按账本返回缺失的变更条目，再让该路用当前账本参与混音，不能用携带的旧增益覆盖房间里的当前增益。
11. Snapshot 带版本号 1 与房间配置，Restore 只接受版本 1 且 Capacity、BlockSize 完全一致的快照，否则返回 ErrSnapshotMismatch；恢复后参会者版本、已提交块与账本必须能继续使用。

硬约束：Register、Leave、Reconnect、SetGain、SetMute、Submit、Render 之间互斥，一次渲染读到的参会者状态与块必须来自同一时刻；账本版本严格递增，重连补放按版本而不是按到达顺序；房间容量与块长是硬上限，超限一律报错；房间状态要能通过快照跨重启延续。

交付物是一份 N-1 混音的对账记录：三路场景下逐听者的块内样本和、一路增益变化前后的版本与账本条目、以及重连补放返回的条目清单。
