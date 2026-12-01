package task

import (
	"errors"
	"sort"
	"sync"
)

var (
	// ErrInvalidConfig 表示分队配置不合法。
	ErrInvalidConfig = errors.New("invalid config")
	// ErrInvalidInput 表示玩家号、评分或队伍成员不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrDuplicatePlayer 表示玩家号重复登记。
	ErrDuplicatePlayer = errors.New("duplicate player")
	// ErrUnknownPlayer 表示玩家尚未登记。
	ErrUnknownPlayer = errors.New("unknown player")
	// ErrDuplicateParty 表示队伍号重复提交。
	ErrDuplicateParty = errors.New("duplicate party")
	// ErrAlreadyInParty 表示玩家已经在另一支预组队里。
	ErrAlreadyInParty = errors.New("player already in party")
	// ErrUnbalanced 表示人数无法均分或队伍块超过半场。
	ErrUnbalanced = errors.New("cannot balance")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// SplitConfig 是大厅分队的静态配置。
type SplitConfig struct {
	SwapBudget int
}

// Player 是一名报名玩家。
type Player struct {
	ID     string
	Rating int64
}

// Party 是一支不可拆分的预组队块。
type Party struct {
	ID      string
	Members []string
	Rating  int64
	Size    int
	MinID   string
}

// SplitResult 是一次分队的结果。
type SplitResult struct {
	Left            []string
	Right           []string
	LeftRating      int64
	RightRating     int64
	Diff            int64
	Swaps           int
	StoppedByBudget bool
}

// SplitState 是一份报名与分队状态快照。
type SplitState struct {
	Version int
	Players []Player
	Parties []Party
	History [][2]string
	Last    SplitResult
	Splits  int
	Swaps   int
}

// SplitStats 是大厅分队的汇总指标。
type SplitStats struct {
	Players int
	Parties int
	Splits  int
	Swaps   int
}

// TeamSplit 维护报名玩家、预组队块与分队历史。
type TeamSplit struct {
	mu  sync.Mutex
	cfg SplitConfig

	players     map[string]int64
	playerOrder []string

	parties    map[string]Party
	partyOrder []string
	partyOf    map[string]string
	history    [][2]string

	last   SplitResult
	splits int
	swaps  int
}

type splitBlock struct {
	id      string
	members []string
	rating  int64
	size    int
	minID   string
	order   int
	side    int
}

// NewTeamSplit 按配置建立分队台账。
func NewTeamSplit(cfg SplitConfig) *TeamSplit {
	return &TeamSplit{
		cfg:     cfg,
		players: make(map[string]int64),
		parties: make(map[string]Party),
		partyOf: make(map[string]string),
	}
}

// Register 登记一名报名玩家的评分。
func (t *TeamSplit) Register(playerID string, rating int64) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.cfg.SwapBudget < 0 {
		return ErrInvalidConfig
	}
	if playerID == "" {
		return ErrInvalidInput
	}
	t.init()
	if _, ok := t.players[playerID]; ok {
		return ErrDuplicatePlayer
	}
	if rating < 0 {
		return ErrInvalidInput
	}
	t.players[playerID] = rating
	t.playerOrder = append(t.playerOrder, playerID)
	return nil
}

// SubmitParty 提交一支不可拆分的预组队。
func (t *TeamSplit) SubmitParty(partyID string, members []string) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.cfg.SwapBudget < 0 {
		return ErrInvalidConfig
	}
	if partyID == "" {
		return ErrInvalidInput
	}
	t.init()
	if _, ok := t.parties[partyID]; ok {
		return ErrDuplicateParty
	}
	if len(members) == 0 {
		return ErrInvalidInput
	}

	seen := make(map[string]bool, len(members))
	for _, member := range members {
		if member == "" {
			return ErrInvalidInput
		}
		if _, ok := t.players[member]; !ok {
			return ErrUnknownPlayer
		}
		if seen[member] {
			return ErrInvalidInput
		}
		seen[member] = true
	}
	for _, member := range members {
		if _, ok := t.partyOf[member]; ok {
			return ErrAlreadyInParty
		}
	}

	party := Party{
		ID:      partyID,
		Members: append([]string(nil), members...),
		Size:    len(members),
		MinID:   members[0],
	}
	for _, member := range members {
		party.Rating += t.players[member]
		if member < party.MinID {
			party.MinID = member
		}
	}

	t.parties[partyID] = party
	t.partyOrder = append(t.partyOrder, partyID)
	for _, member := range members {
		t.partyOf[member] = partyID
	}
	return nil
}

// Balance 执行分队并把结果记为上一份。
func (t *TeamSplit) Balance() (SplitResult, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.cfg.SwapBudget < 0 {
		return SplitResult{}, ErrInvalidConfig
	}
	t.init()

	res, err := t.compute()
	if err != nil {
		return SplitResult{}, err
	}
	t.last = cloneResult(res)
	t.splits++
	t.swaps += res.Swaps
	return cloneResult(res), nil
}

// Preview 只计算分队结果，不改变台账。
func (t *TeamSplit) Preview() (SplitResult, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.cfg.SwapBudget < 0 {
		return SplitResult{}, ErrInvalidConfig
	}
	t.init()

	res, err := t.compute()
	if err != nil {
		return SplitResult{}, err
	}
	return cloneResult(res), nil
}

// LastSplit 返回最近一次 Balance 的结果。
func (t *TeamSplit) LastSplit() SplitResult {
	t.mu.Lock()
	defer t.mu.Unlock()
	return cloneResult(t.last)
}

// SetHistory 设置上一局同侧的玩家组合。
func (t *TeamSplit) SetHistory(pairs [][2]string) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.init()
	for _, pair := range pairs {
		if _, ok := t.players[pair[0]]; !ok {
			return ErrUnknownPlayer
		}
		if _, ok := t.players[pair[1]]; !ok {
			return ErrUnknownPlayer
		}
	}
	t.history = cloneHistory(pairs)
	return nil
}

// Snapshot 导出一份分队状态快照。
func (t *TeamSplit) Snapshot() (SplitState, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.init()
	state := SplitState{
		Version: 1,
		History: cloneHistory(t.history),
		Last:    cloneResult(t.last),
		Splits:  t.splits,
		Swaps:   t.swaps,
	}
	state.Players = make([]Player, 0, len(t.playerOrder))
	for _, id := range t.playerOrder {
		state.Players = append(state.Players, Player{ID: id, Rating: t.players[id]})
	}
	state.Parties = make([]Party, 0, len(t.partyOrder))
	for _, id := range t.partyOrder {
		party := t.parties[id]
		party.Members = append([]string(nil), party.Members...)
		state.Parties = append(state.Parties, party)
	}
	return state, nil
}

// Restore 从快照恢复分队状态。
func (t *TeamSplit) Restore(st SplitState) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if st.Version != 1 {
		return ErrInvalidSnapshot
	}
	if st.Splits < 0 || st.Swaps < 0 {
		return ErrInvalidSnapshot
	}

	players := make(map[string]int64, len(st.Players))
	playerOrder := make([]string, 0, len(st.Players))
	for _, player := range st.Players {
		if player.ID == "" || player.Rating < 0 {
			return ErrInvalidSnapshot
		}
		if _, ok := players[player.ID]; ok {
			return ErrInvalidSnapshot
		}
		players[player.ID] = player.Rating
		playerOrder = append(playerOrder, player.ID)
	}

	parties := make(map[string]Party, len(st.Parties))
	partyOrder := make([]string, 0, len(st.Parties))
	partyOf := make(map[string]string)
	for _, candidate := range st.Parties {
		if candidate.ID == "" || len(candidate.Members) == 0 {
			return ErrInvalidSnapshot
		}
		if _, ok := parties[candidate.ID]; ok {
			return ErrInvalidSnapshot
		}
		seen := make(map[string]bool, len(candidate.Members))
		party := Party{
			ID:      candidate.ID,
			Members: append([]string(nil), candidate.Members...),
			Size:    len(candidate.Members),
			MinID:   candidate.Members[0],
		}
		for _, member := range candidate.Members {
			rating, ok := players[member]
			if !ok {
				return ErrInvalidSnapshot
			}
			if seen[member] {
				return ErrInvalidSnapshot
			}
			if _, ok := partyOf[member]; ok {
				return ErrInvalidSnapshot
			}
			seen[member] = true
			party.Rating += rating
			if member < party.MinID {
				party.MinID = member
			}
		}
		parties[candidate.ID] = party
		partyOrder = append(partyOrder, candidate.ID)
		for _, member := range candidate.Members {
			partyOf[member] = candidate.ID
		}
	}

	var history [][2]string
	if st.History != nil {
		history = make([][2]string, len(st.History))
		for i, pair := range st.History {
			if _, ok := players[pair[0]]; !ok {
				return ErrInvalidSnapshot
			}
			if _, ok := players[pair[1]]; !ok {
				return ErrInvalidSnapshot
			}
			history[i] = pair
		}
	}

	t.players = players
	t.playerOrder = playerOrder
	t.parties = parties
	t.partyOrder = partyOrder
	t.partyOf = partyOf
	t.history = history
	t.last = cloneResult(st.Last)
	t.splits = st.Splits
	t.swaps = st.Swaps
	return nil
}

// Stats 返回分队台账汇总指标。
func (t *TeamSplit) Stats() SplitStats {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.init()
	return SplitStats{
		Players: len(t.players),
		Parties: len(t.parties),
		Splits:  t.splits,
		Swaps:   t.swaps,
	}
}

func (t *TeamSplit) init() {
	if t.players == nil {
		t.players = make(map[string]int64)
	}
	if t.parties == nil {
		t.parties = make(map[string]Party)
	}
	if t.partyOf == nil {
		t.partyOf = make(map[string]string)
	}
}

func (t *TeamSplit) compute() (SplitResult, error) {
	total := len(t.players)
	if total%2 != 0 {
		return SplitResult{}, ErrUnbalanced
	}
	half := total / 2
	for _, party := range t.parties {
		if party.Size > half {
			return SplitResult{}, ErrUnbalanced
		}
	}

	blocks := t.buildBlocks()
	sort.SliceStable(blocks, func(i, j int) bool {
		a, b := blocks[i], blocks[j]
		if a.size != b.size {
			return a.size > b.size
		}
		if a.rating != b.rating {
			return a.rating > b.rating
		}
		return a.minID < b.minID
	})
	for i, block := range blocks {
		block.order = i
	}

	if err := placeBlocks(blocks, half); err != nil {
		return SplitResult{}, err
	}

	leftRating, rightRating := sideRatings(blocks)
	swaps, stopped := swapBlocks(blocks, t.cfg.SwapBudget, t.history, leftRating, rightRating)

	left := make([]string, 0)
	right := make([]string, 0)
	var lr, rr int64
	for _, block := range blocks {
		if block.side < 0 {
			left = append(left, block.members...)
			lr += block.rating
		} else {
			right = append(right, block.members...)
			rr += block.rating
		}
	}
	sort.Strings(left)
	sort.Strings(right)

	diff := difference(lr, rr)
	return SplitResult{
		Left:            left,
		Right:           right,
		LeftRating:      lr,
		RightRating:     rr,
		Diff:            diff,
		Swaps:           swaps,
		StoppedByBudget: stopped,
	}, nil
}

func (t *TeamSplit) buildBlocks() []*splitBlock {
	blocks := make([]*splitBlock, 0, len(t.players))
	for _, id := range t.playerOrder {
		if _, ok := t.partyOf[id]; ok {
			continue
		}
		blocks = append(blocks, &splitBlock{
			id:      id,
			members: []string{id},
			rating:  t.players[id],
			size:    1,
			minID:   id,
		})
	}
	for _, partyID := range t.partyOrder {
		party := t.parties[partyID]
		block := &splitBlock{
			id:      partyID,
			members: append([]string(nil), party.Members...),
			size:    party.Size,
			minID:   party.MinID,
		}
		for _, member := range party.Members {
			block.rating += t.players[member]
		}
		blocks = append(blocks, block)
	}
	return blocks
}

func placeBlocks(blocks []*splitBlock, half int) error {
	n := len(blocks)
	reach := make([][]uint64, n+1)
	reach[n] = newBitset(half)
	reach[n][0] = 1
	for i := n - 1; i >= 0; i-- {
		next := make([]uint64, len(reach[i+1]))
		copy(next, reach[i+1])
		orShift(next, reach[i+1], blocks[i].size)
		reach[i] = next
	}
	if !hasBitset(reach[0], half) {
		return ErrUnbalanced
	}

	leftCount, rightCount := 0, 0
	var leftRating, rightRating int64
	for i, block := range blocks {
		preferLeft := leftCount < rightCount
		if leftCount == rightCount {
			switch {
			case leftRating < rightRating:
				preferLeft = true
			case rightRating < leftRating:
				preferLeft = false
			default:
				preferLeft = true
			}
		}

		placeLeft := false
		if preferLeft {
			if canPlaceLeft(i, leftCount, block.size, half, reach) {
				placeLeft = true
			} else if canPlaceRight(i, rightCount, block.size, half, reach) {
				placeLeft = false
			} else {
				return ErrUnbalanced
			}
		} else {
			if canPlaceRight(i, rightCount, block.size, half, reach) {
				placeLeft = false
			} else if canPlaceLeft(i, leftCount, block.size, half, reach) {
				placeLeft = true
			} else {
				return ErrUnbalanced
			}
		}

		if placeLeft {
			block.side = -1
			leftCount += block.size
			leftRating += block.rating
		} else {
			block.side = 1
			rightCount += block.size
			rightRating += block.rating
		}
	}
	if leftCount != half || rightCount != half {
		return ErrUnbalanced
	}
	return nil
}

func canPlaceLeft(index, leftCount, size, half int, reach [][]uint64) bool {
	if leftCount+size > half {
		return false
	}
	return hasBitset(reach[index+1], half-leftCount-size)
}

func canPlaceRight(index, rightCount, size, half int, reach [][]uint64) bool {
	if rightCount+size > half {
		return false
	}
	return hasBitset(reach[index+1], half-rightCount-size)
}

func newBitset(limit int) []uint64 {
	return make([]uint64, limit/64+1)
}

func hasBitset(bits []uint64, value int) bool {
	if value < 0 {
		return false
	}
	index := value / 64
	if index >= len(bits) {
		return false
	}
	return bits[index]&(uint64(1)<<uint(value%64)) != 0
}

func orShift(dst, src []uint64, shift int) {
	wordShift := shift / 64
	bitShift := uint(shift % 64)
	for i, value := range src {
		if value == 0 {
			continue
		}
		index := i + wordShift
		if index < len(dst) {
			dst[index] |= value << bitShift
		}
		if bitShift != 0 && index+1 < len(dst) {
			dst[index+1] |= value >> (64 - bitShift)
		}
	}
}

func sideRatings(blocks []*splitBlock) (int64, int64) {
	var left, right int64
	for _, block := range blocks {
		if block.side < 0 {
			left += block.rating
		} else {
			right += block.rating
		}
	}
	return left, right
}

func swapBlocks(blocks []*splitBlock, budget int, history [][2]string, leftRating, rightRating int64) (int, bool) {
	sideOf := make(map[string]int, len(blocks))
	for _, block := range blocks {
		for _, member := range block.members {
			sideOf[member] = block.side
		}
	}

	swaps := 0
	for {
		diff := difference(leftRating, rightRating)
		leftBlock, rightBlock := bestRatingSwap(blocks, leftRating, rightRating, diff)
		if leftBlock != nil {
			if swaps >= budget {
				return swaps, true
			}
			applySwap(leftBlock, rightBlock, sideOf)
			leftRating = leftRating - leftBlock.rating + rightBlock.rating
			rightRating = rightRating - rightBlock.rating + leftBlock.rating
			swaps++
			continue
		}

		leftBlock, rightBlock = bestHistorySwap(blocks, history, sideOf, leftRating, rightRating, diff)
		if leftBlock != nil {
			if swaps >= budget {
				return swaps, true
			}
			applySwap(leftBlock, rightBlock, sideOf)
			leftRating = leftRating - leftBlock.rating + rightBlock.rating
			rightRating = rightRating - rightBlock.rating + leftBlock.rating
			swaps++
			continue
		}
		return swaps, false
	}
}

func bestRatingSwap(blocks []*splitBlock, leftRating, rightRating, diff int64) (*splitBlock, *splitBlock) {
	var bestLeft, bestRight *splitBlock
	var bestGain int64
	for _, left := range blocks {
		if left.side >= 0 {
			continue
		}
		for _, right := range blocks {
			if right.side <= 0 || left.size != right.size {
				continue
			}
			newLeft := leftRating - left.rating + right.rating
			newRight := rightRating - right.rating + left.rating
			gain := diff - difference(newLeft, newRight)
			if gain > bestGain {
				bestGain = gain
				bestLeft = left
				bestRight = right
			}
		}
	}
	return bestLeft, bestRight
}

func bestHistorySwap(blocks []*splitBlock, history [][2]string, sideOf map[string]int, leftRating, rightRating, diff int64) (*splitBlock, *splitBlock) {
	if len(history) == 0 {
		return nil, nil
	}
	currentConflicts := countConflicts(history, sideOf, nil, nil)
	var bestLeft, bestRight *splitBlock
	bestReduction := 0
	for _, left := range blocks {
		if left.side >= 0 {
			continue
		}
		for _, right := range blocks {
			if right.side <= 0 || left.size != right.size {
				continue
			}
			newLeft := leftRating - left.rating + right.rating
			newRight := rightRating - right.rating + left.rating
			if difference(newLeft, newRight) != diff {
				continue
			}
			conflicts := countConflicts(history, sideOf, left, right)
			reduction := currentConflicts - conflicts
			if reduction > bestReduction {
				bestReduction = reduction
				bestLeft = left
				bestRight = right
			}
		}
	}
	return bestLeft, bestRight
}

func countConflicts(history [][2]string, sideOf map[string]int, left, right *splitBlock) int {
	count := 0
	for _, pair := range history {
		if conflictSide(pair[0], sideOf, left, right) == conflictSide(pair[1], sideOf, left, right) {
			count++
		}
	}
	return count
}

func conflictSide(playerID string, sideOf map[string]int, left, right *splitBlock) int {
	if left != nil && contains(left, playerID) {
		return 1
	}
	if right != nil && contains(right, playerID) {
		return -1
	}
	return sideOf[playerID]
}

func contains(block *splitBlock, playerID string) bool {
	for _, member := range block.members {
		if member == playerID {
			return true
		}
	}
	return false
}

func applySwap(left, right *splitBlock, sideOf map[string]int) {
	left.side = 1
	right.side = -1
	for _, member := range left.members {
		sideOf[member] = 1
	}
	for _, member := range right.members {
		sideOf[member] = -1
	}
}

func difference(left, right int64) int64 {
	if left < right {
		return right - left
	}
	return left - right
}

func cloneResult(result SplitResult) SplitResult {
	if result.Left != nil {
		result.Left = append([]string{}, result.Left...)
	}
	if result.Right != nil {
		result.Right = append([]string{}, result.Right...)
	}
	return result
}

func cloneHistory(history [][2]string) [][2]string {
	if history == nil {
		return nil
	}
	cloned := make([][2]string, len(history))
	copy(cloned, history)
	return cloned
}
