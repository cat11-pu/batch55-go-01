相册服务的上传网关这一周连吃两张工单：一张三百帧的动图把解码线程内存顶到告警线，而每帧仅五百多像素见方；缩略图链路把四千像素宽的静图按整图解码，明明可取二分之一档。范围是 gsb/batch55-go-vuln-22 的 image_pixel_budget.go，包名 task，核心类型 PixelBudget，负责在真正解码像素之前，依据容器里读到的尺寸、帧数与格式支持的降采样档位算出解码计划和预留像素。帧数允许用容器级扫描得到，例如沿 GIF 的图像描述块逐个计数、读 APNG 的帧控制块，不要求解码任何一帧像素；主线是帧数乘宽乘高的几何核算与档位选择，不是按请求数记账。

登记格式用 RegisterFormat(name string, tiers []int) error，单张图出计划用 PlanFor(desc ImageDescriptor) (Plan, error)，整批预留用 ReserveBatch(descs []ImageDescriptor) ([]Plan, error)，归还走 ReleaseBatch(ids []string) int；预算占用量由 BudgetUsed() int64 与 Remaining() int64 给出，单条查询用 Explain(id string) (Plan, error)，Snapshot() (PixelState, error)、Restore(PixelState) error 与 Stats() PixelStats 管延续和汇总。

要落地的行为：
1. RegisterFormat 的格式名去空白转小写，空名返回 ErrInvalidFormat；档位列表必须全为正整数且包含 1 档，否则返回 ErrInvalidTier；重复登记同一格式返回 ErrFormatExists。
2. 档位集合去重后按升序保存，1 档表示原尺寸解码；只允许从该格式登记的集合里挑档，不许返回集合外的整数。
3. PlanFor 要求编号、格式非空，宽高大于零，帧数至少为一，缺一项返回 ErrInvalidDescriptor；格式未登记返回 ErrUnknownFormat。
4. 帧数必须先过独立闸门：帧数超过 MaxFrames 返回 ErrTooManyFrames，哪怕单帧像素远低于单帧上限，两条上限独立。
5. 单帧像素等于宽乘高，超过 MaxFramePixels 返回 ErrFramePixels；这一项在总预算之前判定。
6. 多帧总像素是帧数乘单帧像素，动图不降采样；超过 MaxTotalPixels 返回 ErrPixelBudget，未超时档位固定 1、预留为总像素。
7. 单帧静态图总像素即单帧像素，未超 MaxTotalPixels 时档位 1、预留为单帧像素。
8. 单帧静态图超预算时，按登记的档位从小到大试：解码宽高分别用原始宽高整除档位并向下取整，取整后任一维小于一则该档不可用，第一个使降采样后像素不超预算的档位就是结果。
9. 没有登记档位能把单帧静态图压进预算时返回 ErrNoViableSubsample，不能编造档位，也不能对只登记 1 档的格式返回二档。
10. ReserveBatch 整批成败：先逐张出计划，任何一张出错都整批拒绝并让拒绝计数加一，前几张不得留下预留，BudgetUsed 回到进入前的值。
11. 整批预留之和加上已用量超过 RequestPixels 时返回 ErrRequestBudget 并整批回滚；同一编号在一批里重复且几何一致只占一份，编号已存在但几何不同返回 ErrReservationConflict。
12. Snapshot 输出版本 1 的格式表、预留记录与计数，Restore 只接受版本 1，其余返回 ErrStateMismatch；Reset 清空预留与计数、保留格式。

整批回滚的实例：请求预算五百万像素时，JPEG 2000×1000（档位 1、2、4、8）与 PNG 2000×2000（只登记 1 档）同批提交，合计六百万必须整批拒绝，单独提交前者才应成功。

并发与容量：RegisterFormat、PlanFor、ReserveBatch、ReleaseBatch、Snapshot 之间互斥，一次 Snapshot 取到的格式表与预留集合来自同一时刻；整批预留要作为一个原子动作完成，失败时不能留下半批占用；请求预算按像素总量硬性拒绝，已归还的像素必须立刻回到可用额度，Explain 对不存在的编号返回 ErrUnknownReservation。

自查以 go test ./... 的 15 条用例全部通过为准，不得修改或跳过用例、不得按固定输入写死结论；并发与快照恢复自行验证；只做本地实现，只依赖标准库。

交付物是一张按编号排列的解码计划表：每行写出格式、原始宽高与帧数、所选档位、降采样后宽高、预留像素，以及被拒时卡在帧数、单帧、总预算还是无档可用。
