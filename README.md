客服系统上线换绑功能的第一天，就有用户在旧邮箱还能收信的情况下被切到了新邮箱；另一些用户在同一小时里连续提交了三次申请，第三次把前两次的确认凭据全部冲掉，客服只能手工回滚。换绑本应是低频操作，现在却成了客服工单里占比最高的一类。范围是 gsb/batch55-go-auth-14 的 identifier_change_claim.go，包名 task，核心类型 ChangeClaim，负责账号主标识的换绑申请：冻结新标识、分别校验两侧确认凭据，两次齐备才切换。设计上旧标识与新标识各确认一次才算数，任何一侧缺失都不能落地。

公开接口：NewChangeClaim(cfg ClaimConfig) *ChangeClaim；RegisterAccount(account, identifier, code string) error；SetCode(identifier, code string) error；IdentifierFor(account string) (string, bool)；Request(account, newIdentifier string) (string, error)；ConfirmOld(claimID, code string) error；ConfirmNew(claimID, code string) error；Cancel(claimID string) error；Pending(account string) (PendingClaim, bool)；Claim(claimID string) (PendingClaim, bool)；Login(identifier, code string) (string, error)；Recover(identifier string) (string, error)；Sweep() int；Stats() ClaimStats；Snapshot() ClaimSnapshot；Restore(snap ClaimSnapshot) error。

需要落地的行为：
1. RegisterAccount 登记账号、主标识与确认凭据，账号重复返回 ErrAccountExists，标识已被占用返回 ErrIdentifierTaken。
2. SetCode 为任意标识写入确认凭据，标识或凭据为空返回 ErrInvalidInput。
3. Request 要求账号已登记、新标识非空且已经写入确认凭据；与当前主标识相同返回 ErrSameIdentifier，被其它账号占用返回 ErrIdentifierTaken。
4. 同一账号已有待定申请时再次发起返回 ErrClaimPending，原申请的两侧确认状态与到期时间都不能变。
5. 待定期间新标识被冻结，既不能登记给其它账号，也不能再次发起同样的申请。
6. ConfirmOld 与 ConfirmNew 分别核对旧、新标识的确认凭据，凭据不符返回 ErrProofInvalid，对应一侧保持未确认。
7. 两侧都确认后主标识切换到新标识，申请转为 applied，冻结解除，IdentifierFor 返回新值。
8. 只有一侧确认时申请保持 pending，主标识不变，Pending 能查到两侧各自的确认状态。
9. 待定期内用新标识登录或找回必须失败并返回 ErrIdentifierNotActive，旧标识仍可正常登录与找回。
10. 申请超过有效期后 Pending 与 Sweep 都会撤销它，冻结的新标识释放，主标识保持旧值，释放后的标识可以立刻被同一账号重新申请。
11. Cancel 撤销待定申请并释放新标识，之后可以重新发起；Snapshot 导出账号、凭据与申请表，Restore 只接受版本 1 并重建冻结关系。

硬约束：RegisterAccount、Request、ConfirmOld、ConfirmNew、Cancel、Sweep 之间互斥，一次确认读到的申请与凭据必须来自同一时刻；两侧确认必须成对，任何一侧的重复确认都按幂等处理，不能把另一侧顺带点亮；账号表、凭据表与申请表要能通过快照跨重启延续，恢复后待定申请仍能继续确认；过期撤销与主动取消走同一套释放逻辑，不允许留下悬空的冻结项；自查以 go test ./... 全量通过为准。

换绑状态表需要列出：只确认新标识、只确认旧标识、两侧齐备三种状态下的主标识取值，以及待定期用新标识登录时拿到的返回码。
