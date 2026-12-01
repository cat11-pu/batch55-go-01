package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrInvalidInput 表示实体、来源标识或请求标识缺失。
	ErrInvalidInput = errors.New("invalid input")
	// ErrArtifactLength 表示 artifact 的字符数不是 88。
	ErrArtifactLength = errors.New("artifact length invalid")
	// ErrUnsupportedType 表示 artifact 的 TypeCode 不是 0x0004。
	ErrUnsupportedType = errors.New("unsupported artifact type")
	// ErrArtifactEncoding 表示 artifact 含有非十六进制字符。
	ErrArtifactEncoding = errors.New("artifact encoding invalid")
	// ErrSourceIDTaken 表示 SourceID 已经登记过。
	ErrSourceIDTaken = errors.New("source id registered")
	// ErrUnknownSourceID 表示 SourceID 没有对应的实体。
	ErrUnknownSourceID = errors.New("unknown source id")
	// ErrEndpointIndex 表示 EndpointIndex 超出端点列表范围。
	ErrEndpointIndex = errors.New("endpoint index out of range")
	// ErrResponseMismatch 表示解析响应的 InResponseTo 与请求不配对。
	ErrResponseMismatch = errors.New("response mismatch")
	// ErrEndpointTimeout 表示端点解析超时。
	ErrEndpointTimeout = errors.New("endpoint timeout")
	// ErrUpstreamStatus 表示端点返回 5xx。
	ErrUpstreamStatus = errors.New("upstream status")
)

// Artifact 是解码后的四段 artifact。
type Artifact struct {
	TypeCode      uint16
	EndpointIndex uint16
	SourceID      string
	MessageHandle string
}

// IdPConfig 是一个身份提供方的路由信息。
type IdPConfig struct {
	EntityID  string
	SourceID  string
	Endpoints []string
}

// ResolutionResponse 是端点返回的解析结果。
type ResolutionResponse struct {
	InResponseTo string
	StatusCode   int
	Body         string
}

// RouteResult 是一次成功路由的结论。
type RouteResult struct {
	EntityID      string
	Endpoint      string
	EndpointIndex uint16
	Body          string
}

// FailureRecord 记录一次端点尝试的失败。
type FailureRecord struct {
	EntityID      string
	Endpoint      string
	EndpointIndex uint16
	Reason        string
}

// RouteStats 汇总实体、路由、失败与致命计数。
type RouteStats struct {
	IdPs     int
	Routes   int
	Failures int
	Fatal    int
}

// RouteSnapshot 是实体表、失败记录与统计的可持久化快照。
type RouteSnapshot struct {
	Version  int
	IdPs     []IdPConfig
	Failures []FailureRecord
	Stats    RouteStats
}

// Fetcher 按端点地址发起一次解析请求。
type Fetcher func(endpoint string) (ResolutionResponse, error)

// ArtifactRoute 负责 artifact 解码与端点路由。
type ArtifactRoute struct{}

// NewArtifactRoute 创建一个空路由器。
func NewArtifactRoute() *ArtifactRoute {
	return &ArtifactRoute{}
}

// RegisterIdP 登记一个身份提供方的路由信息。
func (r *ArtifactRoute) RegisterIdP(cfg IdPConfig) error {
	return errNotImplemented
}

// Resolve 按 SourceID 查询实体与端点列表。
func (r *ArtifactRoute) Resolve(sourceID string) (IdPConfig, bool) {
	return IdPConfig{}, false
}

// Decode 把 artifact 拆成四段。
func (r *ArtifactRoute) Decode(artifact string) (Artifact, error) {
	return Artifact{}, errNotImplemented
}

// Route 按 artifact 选择端点并解析断言。
func (r *ArtifactRoute) Route(fetch Fetcher, artifact, requestID string) (RouteResult, error) {
	return RouteResult{}, errNotImplemented
}

// BindResponse 核对解析响应与请求的配对关系。
func (r *ArtifactRoute) BindResponse(resp ResolutionResponse, requestID string) error {
	return errNotImplemented
}

// Failures 返回按尝试顺序排列的失败记录。
func (r *ArtifactRoute) Failures() []FailureRecord {
	return nil
}

// Stats 返回实体、路由、失败与致命计数。
func (r *ArtifactRoute) Stats() RouteStats {
	return RouteStats{}
}

// Snapshot 导出实体表、失败记录与统计。
func (r *ArtifactRoute) Snapshot() RouteSnapshot {
	return RouteSnapshot{}
}

// Restore 从快照恢复状态。
func (r *ArtifactRoute) Restore(snap RouteSnapshot) error {
	return errNotImplemented
}
