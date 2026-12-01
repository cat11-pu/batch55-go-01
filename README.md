直播频道的字幕组在回看录播时发现，主持人的口播字幕从某一句开始整段错位，前一句还停在屏幕上，新一句却叠进了不存在的第四行；同一路信号在另一家机顶盒上只显示前两行。信号里没有独立的字幕轨，字幕混在视频的 cc_data 三元组里，每三个字节一组。范围是 gsb/batch55-go-av-08 的 dtvcc_rollup_decoder.go，包名 task，重组器类型 CaptionRollup。

CaptionRollup 的装配流程从 NewCaptionRollup(cfg RollupConfig) 开始，逐组调用 Feed(b0, b1, b2 byte) 送三元组；已经重组好的服务块可以走 FeedService(service int, payload []byte) 直接回放。计量用 Packets、PayloadBytes、SequenceBreaks、PendingBytes，服务块用 Blocks(service int)，窗口用 WindowLines(window int) 与 WindowRows(window int)；Snapshot、Restore、Stats、Reset 负责搬迁。

需要落地的行为：
1. 三元组校验：首字节最高位必须为 1，最低两位只接受 3（新包起点）与 2（包体续接），其余一律返回 ErrInvalidTriplet，且不改变任何计数。
2. 新包起点的第二字节同时带两位序列号与六位 packet_size；包体实际长度是 packet_size 乘二再减一，不含这一字节头，六十四档长度都要按这个换算，不能把 packet_size 直接当包体字节数。
3. 包体没收齐时由后续续接三元组补足；没有进行中的包却收到续接字节返回 ErrUnexpectedData；新的包起点打断未完成包时，半包计入丢弃并从新包重新开始。
4. 序列号按模四连续，完成包时与上一包比对；跳变只累计序列断点并丢弃已挂起的半截服务块，当前包体仍按新起点解析。
5. 服务块头拆成三位服务号与五位块长；块长大于当前包剩余字节时整块挂起，由下一包继续取剩余字节，直到声明的长度收齐才归档。
6. 挂起期间遇到序列跳变、包被新起点打断或包提前结束，整块丢弃，不能把两段不同来源的字节拼成一个服务块；块恰好收齐后，同一包体剩余的字节按新的块头继续解析。
7. 服务号必须落在一到 MaxServices 之间；Blocks 返回指定服务已完成块的荷载副本，FeedService 对越界服务号返回 ErrUnknownService。
8. DefineWindow 命令为 0x18 加窗口号、行数、列数，行数限一到十五、列数限一到四十二；重定义同一窗口会清空原有文本并把笔位移到末行行首。
9. 可打印字符写到当前窗口的笔位并右移笔位；SetPenLocation 命令为 0x19 加窗口号、行、列，只有行列都落在窗口内才生效，越界的整条命令忽略，窗口行数与已有字符都不变。
10. 回车让第 i 行取第 i 加一行的内容、最后一行清空，笔位回到末行行首；窗口始终只保留 DefineWindow 给出的行数，最旧一行随上卷丢弃，绝不能无限追加新行。
11. 快照带版本号 1、配置、窗口、已完成块、未完成包、半截服务块、序列状态与计数；Restore 只接受版本 1 且配置一致的快照，否则返回 ErrSnapshotMismatch；Reset 清空全部状态与计数。

硬约束：未完成包与半截服务块合计不得超过 MaxPendingBytes，超过按 ErrPendingOverflow 处理并丢弃；序列号与块长的顺序判断必须先于窗口写入，跳变不得污染已归档的服务块；窗口、块与未完成状态要能通过快照跨进程延续，恢复后不得回放已经消费过的三元组。

交付物是一份重组回放记录：三个三元组拼出的包计数与五字节服务块内容、跨包块收齐后的五字节荷载与序列断点计数，以及三行窗口在三次回车后的三行文本。
