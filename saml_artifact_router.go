package task

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
)

const (
	artifactLength  = 88
	sourceIDLength  = 40
	typeCodeSAMLArt = uint16(0x0004)
	snapshotVersion = 1

	reasonTimeout    = "timeout"
	reasonUpstream   = "upstream"
	reasonMismatch   = "mismatch"
	reasonInvalid    = "invalid_input"
	reasonFetchError = "error"
)

var (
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
type ArtifactRoute struct {
	mu       sync.Mutex
	idps     map[string]IdPConfig
	idpOrder []string
	failures []FailureRecord
	stats    RouteStats
}

// NewArtifactRoute 创建一个空路由器。
func NewArtifactRoute() *ArtifactRoute {
	return &ArtifactRoute{idps: make(map[string]IdPConfig)}
}

// RegisterIdP 登记一个身份提供方的路由信息。
func (r *ArtifactRoute) RegisterIdP(cfg IdPConfig) error {
	if cfg.EntityID == "" {
		return ErrInvalidInput
	}
	if len(cfg.SourceID) != sourceIDLength || !isHexString(cfg.SourceID) {
		return ErrInvalidInput
	}
	if len(cfg.Endpoints) == 0 {
		return ErrInvalidInput
	}

	sourceKey := strings.ToLower(cfg.SourceID)
	endpoints := cloneStrings(cfg.Endpoints)

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.idps == nil {
		r.idps = make(map[string]IdPConfig)
	}
	if _, exists := r.idps[sourceKey]; exists {
		return ErrSourceIDTaken
	}

	r.idps[sourceKey] = IdPConfig{
		EntityID:  cfg.EntityID,
		SourceID:  sourceKey,
		Endpoints: endpoints,
	}
	r.idpOrder = append(r.idpOrder, sourceKey)
	r.stats.IdPs = len(r.idpOrder)
	return nil
}

// Resolve 按 SourceID 查询实体与端点列表。
func (r *ArtifactRoute) Resolve(sourceID string) (IdPConfig, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	cfg, ok := r.idps[strings.ToLower(sourceID)]
	if !ok {
		return IdPConfig{}, false
	}
	cfg.Endpoints = cloneStrings(cfg.Endpoints)
	return cfg, true
}

// Decode 把 artifact 拆成四段。
func (r *ArtifactRoute) Decode(artifactText string) (Artifact, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return decodeArtifact(artifactText)
}

// BindResponse 核对解析响应与请求的配对关系。
func (r *ArtifactRoute) BindResponse(resp ResolutionResponse, requestID string) error {
	if requestID == "" {
		return ErrInvalidInput
	}
	if resp.InResponseTo != requestID {
		return ErrResponseMismatch
	}
	return nil
}

// Route 按 artifact 选择端点并解析断言。
func (r *ArtifactRoute) Route(fetch Fetcher, artifactText, requestID string) (RouteResult, error) {
	artifact, err := r.Decode(artifactText)
	if err != nil {
		r.bumpFatal()
		return RouteResult{}, err
	}

	cfg, ok := r.Resolve(artifact.SourceID)
	if !ok {
		r.bumpFatal()
		return RouteResult{}, ErrUnknownSourceID
	}

	start := int(artifact.EndpointIndex)
	if start >= len(cfg.Endpoints) {
		r.bumpFatal()
		return RouteResult{}, ErrEndpointIndex
	}

	// 从 EndpointIndex 指向的端点开始；可重试失败时只换到紧随其后的下一个端点一次。
	indices := []int{start}
	if next := start + 1; next < len(cfg.Endpoints) {
		indices = append(indices, next)
	}

	var lastErr error
	for attempt, index := range indices {
		endpoint := cfg.Endpoints[index]
		resp, fetchErr := fetch(endpoint)
		endpointIndex := uint16(index)

		if fetchErr != nil {
			reason := reasonFetchError
			retryable := false
			if errors.Is(fetchErr, ErrEndpointTimeout) {
				reason = reasonTimeout
				retryable = true
			}
			r.appendFailure(FailureRecord{
				EntityID:      cfg.EntityID,
				Endpoint:      endpoint,
				EndpointIndex: endpointIndex,
				Reason:        reason,
			})
			lastErr = fetchErr
			if retryable && attempt == 0 && len(indices) > 1 {
				continue
			}
			return RouteResult{}, fetchErr
		}

		if isServerErrorStatus(resp.StatusCode) {
			r.appendFailure(FailureRecord{
				EntityID:      cfg.EntityID,
				Endpoint:      endpoint,
				EndpointIndex: endpointIndex,
				Reason:        reasonUpstream,
			})
			lastErr = ErrUpstreamStatus
			if attempt == 0 && len(indices) > 1 {
				continue
			}
			return RouteResult{}, ErrUpstreamStatus
		}

		if bindErr := r.BindResponse(resp, requestID); bindErr != nil {
			reason := reasonMismatch
			if !errors.Is(bindErr, ErrResponseMismatch) {
				reason = reasonInvalid
			}
			r.appendFailure(FailureRecord{
				EntityID:      cfg.EntityID,
				Endpoint:      endpoint,
				EndpointIndex: endpointIndex,
				Reason:        reason,
			})
			r.bumpFatal()
			return RouteResult{}, bindErr
		}

		r.bumpRoutes()
		return RouteResult{
			EntityID:      cfg.EntityID,
			Endpoint:      endpoint,
			EndpointIndex: endpointIndex,
			Body:          resp.Body,
		}, nil
	}

	return RouteResult{}, lastErr
}

// Failures 返回按尝试顺序排列的失败记录。
func (r *ArtifactRoute) Failures() []FailureRecord {
	r.mu.Lock()
	defer r.mu.Unlock()

	records := make([]FailureRecord, len(r.failures))
	copy(records, r.failures)
	return records
}

// Stats 返回实体、路由、失败与致命计数。
func (r *ArtifactRoute) Stats() RouteStats {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.stats
}

// Snapshot 导出实体表、失败记录与统计。
func (r *ArtifactRoute) Snapshot() RouteSnapshot {
	r.mu.Lock()
	defer r.mu.Unlock()

	snapshot := RouteSnapshot{
		Version:  snapshotVersion,
		Failures: make([]FailureRecord, len(r.failures)),
		Stats:    r.stats,
	}
	copy(snapshot.Failures, r.failures)

	snapshot.IdPs = make([]IdPConfig, 0, len(r.idpOrder))
	for _, key := range r.idpOrder {
		cfg := r.idps[key]
		cfg.Endpoints = cloneStrings(cfg.Endpoints)
		snapshot.IdPs = append(snapshot.IdPs, cfg)
	}
	snapshot.Stats.IdPs = len(snapshot.IdPs)
	return snapshot
}

// Restore 从快照恢复状态。
func (r *ArtifactRoute) Restore(snap RouteSnapshot) error {
	if snap.Version != snapshotVersion {
		return ErrInvalidInput
	}

	idps := make(map[string]IdPConfig, len(snap.IdPs))
	order := make([]string, 0, len(snap.IdPs))
	for _, cfg := range snap.IdPs {
		key := strings.ToLower(cfg.SourceID)
		if _, exists := idps[key]; exists {
			continue
		}
		cfg.SourceID = key
		cfg.Endpoints = cloneStrings(cfg.Endpoints)
		idps[key] = cfg
		order = append(order, key)
	}

	records := make([]FailureRecord, len(snap.Failures))
	copy(records, snap.Failures)
	stats := snap.Stats
	stats.IdPs = len(order)

	r.mu.Lock()
	defer r.mu.Unlock()
	r.idps = idps
	r.idpOrder = order
	r.failures = records
	r.stats = stats
	return nil
}

func (r *ArtifactRoute) appendFailure(record FailureRecord) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failures = append(r.failures, record)
	r.stats.Failures++
}

func (r *ArtifactRoute) bumpFatal() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stats.Fatal++
}

func (r *ArtifactRoute) bumpRoutes() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stats.Routes++
}

func decodeArtifact(artifactText string) (Artifact, error) {
	if len(artifactText) != artifactLength {
		return Artifact{}, ErrArtifactLength
	}

	typeSegment := artifactText[0:4]
	indexSegment := artifactText[4:8]
	sourceSegment := artifactText[8 : 8+sourceIDLength]
	handleSegment := artifactText[8+sourceIDLength : artifactLength]

	if !isHexString(typeSegment) || !isHexString(indexSegment) ||
		!isHexString(sourceSegment) || !isHexString(handleSegment) {
		return Artifact{}, ErrArtifactEncoding
	}

	typeBytes, err := hex.DecodeString(typeSegment)
	if err != nil {
		return Artifact{}, ErrArtifactEncoding
	}
	if binary.BigEndian.Uint16(typeBytes) != typeCodeSAMLArt {
		return Artifact{}, ErrUnsupportedType
	}

	indexBytes, err := hex.DecodeString(indexSegment)
	if err != nil {
		return Artifact{}, ErrArtifactEncoding
	}

	return Artifact{
		TypeCode:      typeCodeSAMLArt,
		EndpointIndex: binary.BigEndian.Uint16(indexBytes),
		SourceID:      strings.ToLower(sourceSegment),
		MessageHandle: strings.ToLower(handleSegment),
	}, nil
}

func isHexString(value string) bool {
	for i := 0; i < len(value); i++ {
		c := value[i]
		if c >= '0' && c <= '9' {
			continue
		}
		if c >= 'a' && c <= 'f' {
			continue
		}
		if c >= 'A' && c <= 'F' {
			continue
		}
		return false
	}
	return true
}

func cloneStrings(values []string) []string {
	cloned := make([]string, len(values))
	copy(cloned, values)
	return cloned
}

func isServerErrorStatus(statusCode int) bool {
	return statusCode >= 500 && statusCode <= 599
}
