农场里的固件分发服务在跨洲链路上丢包严重，运维把块大小从 512 调到 8192 以后，超过 32MB 的镜像总在后半段停住，抓包显示发送端一直重发同一个块号，接收端却在等一个永远不会来的序号。范围是 gsb/batch55-go-net-12 的 tftp_option_negotiator.go，包名 task，核心类型 TftpSession，负责把读写选项谈成一组固定参数，再按块推进一次传输，并在超时后重发当前块。

调用入口是 NewTftpSession(cfg TftpConfig) *TftpSession；Request(filename string, opts map[string]string) (RequestPlan, error)；ApplyOACK(opts map[string]string) error；NextBlock() (Block, error)；OnAck(block uint16, now time.Time) (Progress, error)；OnTimeout(now time.Time) (Retransmit, error)；Plan() RequestPlan；Phase() string；Stats() TftpStats；Snapshot() (TftpState, error)；Restore(st TftpState) error。RequestPlan 带文件名、模式、生效块大小、超时、文件大小、待协商选项与回退标记，Block 带单调序号、16 位块号、偏移、长度与末块标记。

会话必须做到：
1. Request 在文件名为空时返回 ErrInvalidInput；没有选项时按 512 字节与实例默认超时生成计划，模式固定为 octet。
2. Request 识别 blksize、timeout、tsize 三个选项，blksize 合法范围是 8 到 65464，timeout 是 1 到 255 秒，tsize 必须非负；任一识别到的值非法就整组回退到 512 与默认超时，回退标记置真，待协商选项清空。
3. 未识别的选项既不写进待协商清单，也不影响已经确定下来的块大小与超时。
4. ApplyOACK 只能在 Request 之后调用一次；确认里出现没有提议过的键返回 ErrOptionUnexpected，值与提议不一致返回 ErrOptionMismatch；一致时锁定参数并进入传输阶段。
5. NextBlock 在没有完成协商时返回 ErrInvalidState，上一块还没确认时返回 ErrBlockOutstanding。
6. 每一块都带从 1 开始单调递增的序号和按 65536 取模的块号，偏移等于序号减一乘以块大小，最后一块的末块标记为真。
7. 块号回绕到 0 之后仍然按单调序号继续推进，块号 0 是合法块；回绕前发过的旧块号再来一次确认，不得推进窗口。
8. OnAck 只接受与当前待确认块号相同的确认；不同块号返回 ErrUnexpectedAck 并计入重复计数，待确认块保持原样，随后正确的确认仍能推进。
9. OnTimeout 重发同一块并累加重传次数；次数达到 MaxRetries 之后再次超时返回 ErrRetryExhausted，不允许无限重试。
10. 全部块确认后进入完成阶段，NextBlock 返回 ErrTransferDone；Progress 给出已确认数、剩余数与完成标记。
11. Snapshot 导出带版本号的阶段、计划、序号与计数；Restore 只接受版本 1 且配置一致的状态，恢复后未确认块仍按原块号等待确认。

并发与状态约束：一个会话由单个发送循环推进，NextBlock、OnAck、OnTimeout 互斥；块号可以回绕，但单调序号不允许回退；重传上限与已完成状态要通过快照跨重启延续，恢复后不能把进度算重。

交付物是协商与回绕两份记录：只带 blksize 的提议清单、块号从 65535 跨到 0 之后的序号与块号对照、以及重传次数触顶时的返回码。
