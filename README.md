运维把双向 TLS 的客户端证书轮换脚本跑完之后，一批本该过期的旧证书仍然通过了认证，网关日志里这些请求的用途字段只有服务端用途，吊销检查也因为缓存没刷新而被整段跳过。更早的一版轮换脚本还留下过一类没有客户端用途的叶子证书，网关把它当作普通服务端证书放行了。范围是 gsb/batch55-go-auth-13 的 client_cert_authenticator.go，包名 task，核心类型 CertAuthenticator，负责用内置信任锚构链、检查用途与有效期、结合吊销缓存给出裁决，并把证书指纹绑定到账号。

公开接口：NewCertAuthenticator(cfg CertConfig) *CertAuthenticator；AddAnchor(cert CertRecord) error；Anchor(fingerprint string) (CertRecord, bool)；Verify(chain []CertRecord) (ChainVerdict, error)；BindAccount(fingerprint, account string) error；AccountFor(fingerprint string) (string, bool)；RevokeCache(fingerprint string, revoked bool) error；RevocationState(fingerprint string) (RevocationInfo, bool)；Sweep() int；Stats() CertStats；Snapshot() CertSnapshot；Restore(snap CertSnapshot) error。输入是已经解析好的证书元数据，取时函数由构造参数注入，缓存与吊销记录都带自己的时间窗口。

需要落地的行为：
1. AddAnchor 登记信任锚并保留完整元数据，指纹或主体为空返回 ErrInvalidInput；Anchor 按指纹查询。
2. Verify 接收一条证书链，链为空或叶子指纹为空返回 ErrInvalidInput。
3. 链上相邻证书的签发者必须等于下一张的主体，中间证书必须具备 CA 资格，否则返回 ErrChainBroken。
4. 链末端的签发者必须落到已登记信任锚的主体，找不到返回 ErrUntrustedChain。
5. 链上每张证书都要按验证时刻检查有效期，未生效返回 ErrCertNotYetValid，已过期返回 ErrCertExpired；命中裁决缓存也不能跳过这项检查。
6. 叶子必须显式声明 clientAuth 用途，只有 anyExtendedKeyUsage 或完全没有用途声明都返回 ErrExtKeyUsage。
7. 叶子指纹没有吊销缓存记录返回 ErrRevocationUnknown；记录未过期且标记为已吊销返回 ErrCertRevoked。
8. 吊销缓存超过自身 TTL 但仍在宽限窗口内时按未吊销放行，越过宽限窗口返回 ErrRevocationStale。
9. 通过裁决的结果带叶子指纹、绑定账号、链长、锚主体与是否命中缓存；同一叶子在缓存有效期内再次裁决标记为命中。
10. BindAccount 把指纹绑定到账号，指纹已经绑定别的账号返回 ErrAccountTaken；AccountFor 返回绑定关系。
11. Sweep 清理过期的裁决缓存与吊销记录并返回清理数量；Snapshot 与 Restore 覆盖锚、吊销、绑定与缓存，版本不符返回 ErrInvalidInput。

硬约束：AddAnchor、Verify、BindAccount、RevokeCache、Sweep 之间互斥，一次裁决读到的锚、吊销与绑定必须来自同一时刻；有效期与吊销窗口一律以注入的验证时刻为准，缓存只能省去构链，不能替代时效判断；用途判断以叶子自身的声明为准，不能从锚或中间证书继承；锚、吊销、绑定与缓存要能通过快照跨重启延续，恢复后同一叶子的裁决结果保持不变；自查以 go test ./... 全量通过为准。

认证裁决记录按四项给出：过期叶子在缓存命中时的实际返回、吊销记录跨过 TTL 与跨过宽限的两组时点结果，以及只带 anyExtendedKeyUsage 的叶子拿到的拒绝码。
