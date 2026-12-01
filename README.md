视频监控平台上周发生一次画面串流事故：一路摄像头画面里混进了第三方推来的 RTP 包，同一通道出现两个来源拼接的画面，解码器把关键帧拼错，值班员在回放里看到了不属于本楼的走廊。抓包显示注入包的源端点与会话登记不一致，SSRC 也不在拉流协商的集合里，还有一路在注销之后仍被迟到包重新激活。攻击者要么在媒体端口上盲发 RTP 抢占同一个 SSRC，要么在会话回收后抢注旧标识，把伪造画面塞进解码链路。现有实现只按源端点转发，既不校验 SSRC 归属，也没有注销后的冷却窗口。

范围是 gsb/batch55-go-net-22 的 rtp_ssrc_admission.go，包名 task，核心类型 SsrcAdmission，在 PLAY 时把会话、源端点、允许的 SSRC 与载荷类型登记成媒体源账本，到达的包只有三项全部命中才转发，未登记 SSRC 与跨会话重复归属都按注入处置。

行为要求：
1. NewSsrcAdmission(cfg RTPConfig) 接收墓碑时长与会话空闲超时；Bind(sessionID, endpoint string, ssrcs []uint32, payloadTypes []uint8, now time.Time) 要求会话号与端点非空，端点必须是主机:端口，SSRC 非零且不重复，载荷类型非空且不超过 127。
2. 同一会话号、同一端点重复登记返回错误且账本不变；一个端点只能归属一个活动会话，冲突登记按参数错误拒绝。
3. 同一 SSRC 已被其他活动会话登记时整次登记失败并返回 ErrSsrcInUse，原会话的归属与转发能力不受影响，新会话不能覆盖。
4. OnRTP(packet RTPPacket, now time.Time) 按端点找活动会话，找不到活动会话时先查墓碑：墓碑仍在有效期内返回 tombstoned，墓碑过期或从未登记返回 session_unknown。
5. 命中活动会话后，SSRC 必须在该会话登记的集合里，端点正确但 SSRC 未登记仍判 unknown_ssrc 并丢弃，不能因为源地址正确就转发。
6. 载荷类型不在该会话登记集合内返回 payload_rejected；只有端点、SSRC、载荷类型三项同时命中才记转发并刷新会话活跃时间。
7. Revoke(sessionID string, now time.Time) 注销会话并写入墓碑，墓碑有效期默认 30 秒；墓碑期内的迟到包按已回收丢弃，不能重新激活会话，也不能把 SSRC 重新登记给新会话。
8. Expire(now time.Time) 回收空闲超过默认 60 秒的会话并写入墓碑，返回回收数量；活跃时间只由成功转发的包刷新，被丢弃的包不续命。
9. 墓碑到期后由读取与写入路径统一清理，清理之后的旧包按 session_unknown 处理，SSRC 才允许被新的登记使用。
10. SetPayloadTypes(sessionID string, types []uint8, now time.Time) 替换会话允许的载荷类型，非法或空集合返回参数错误；Lookup、Owner、Sessions 提供只读视图，Sessions 按字典序返回。
11. Stats 分别累计登记、登记失败、收包、转发、未知 SSRC、载荷拒绝、墓碑丢弃、未知会话、注销与超时回收，每次丢弃只落一个分类。
12. Snapshot 导出活动会话、墓碑与计数，版本号固定 1；Restore 只接受版本 1 且会话号、端点、SSRC 集合合法的状态，恢复后墓碑截止时间与活跃时间不回退。

硬约束：Bind、OnRTP、Revoke 与 Expire 可能并发进入，SSRC 归属判定、会话回收与墓碑写入必须在同一个临界区内完成，同一 SSRC 在任意时刻最多只有一个活动归属；墓碑按传入时刻判定有效期，到期即清理；快照恢复后墓碑期内的 SSRC 仍不能被重新登记。

交付物是一份媒体源裁决记录：端点正确但 SSRC 未登记那次的分类计数、两个会话争用同一 SSRC 时后者的登记结果与原会话的转发计数、以及注销后第 29 秒与第 31 秒两个迟到包的裁决对照。
