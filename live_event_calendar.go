package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

var (
	// ErrInvalidInput 表示活动参数或时间范围不合法。
	ErrInvalidInput = errors.New("invalid input")
	// ErrDuplicateEvent 表示活动标识已经排过。
	ErrDuplicateEvent = errors.New("event exists")
	// ErrConflict 表示同组同优先级的窗口发生重叠。
	ErrConflict = errors.New("schedule conflict")
	// ErrUnknownEvent 表示活动没有登记。
	ErrUnknownEvent = errors.New("unknown event")
	// ErrInvalidSnapshot 表示快照版本或内容不合法。
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)

// EventState 是活动在某个时刻的状态。
type EventState string

const (
	// StateScheduled 表示还没到开始时间。
	StateScheduled EventState = "scheduled"
	// StateActive 表示窗口内且是所在组优先级最高的活动。
	StateActive EventState = "active"
	// StateSuspended 表示窗口内但被同组更高优先级活动挂起。
	StateSuspended EventState = "suspended"
	// StateEnded 表示已经过了结束时间。
	StateEnded EventState = "ended"
)

// EventSpec 是一条待排期的活动。
type EventSpec struct {
	EventID  string
	GroupID  string
	Title    string
	Priority int
	Start    time.Time
	End      time.Time
}

// Event 是一条已经排期的活动。
type Event struct {
	EventID  string
	GroupID  string
	Title    string
	Priority int
	Start    time.Time
	End      time.Time
}

// CalendarSnapshot 是一份活动日历快照。
type CalendarSnapshot struct {
	Version int
	Events  []Event
}

// EventCalendar 维护按服务器时间排期的活动窗口。
type EventCalendar struct {
	mu     sync.Mutex
	events map[string]Event
}

// NewEventCalendar 建立一份空的活动日历。
func NewEventCalendar() (*EventCalendar, error) {
	return &EventCalendar{events: make(map[string]Event)}, nil
}

// Schedule 排入一条活动。
func (c *EventCalendar) Schedule(spec EventSpec) error {
	if spec.EventID == "" || spec.GroupID == "" || spec.Priority < 0 ||
		spec.Start.IsZero() || !spec.Start.Before(spec.End) {
		return ErrInvalidInput
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.events == nil {
		c.events = make(map[string]Event)
	}
	if _, ok := c.events[spec.EventID]; ok {
		return ErrDuplicateEvent
	}
	for _, existing := range c.events {
		if existing.GroupID == spec.GroupID &&
			existing.Priority == spec.Priority &&
			windowsOverlap(spec.Start, spec.End, existing.Start, existing.End) {
			return fmt.Errorf("%w: event %q overlaps existing event %q",
				ErrConflict, spec.EventID, existing.EventID)
		}
	}

	c.events[spec.EventID] = Event{
		EventID:  spec.EventID,
		GroupID:  spec.GroupID,
		Title:    spec.Title,
		Priority: spec.Priority,
		Start:    spec.Start,
		End:      spec.End,
	}
	return nil
}

// Cancel 撤下一条活动。
func (c *EventCalendar) Cancel(eventID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if _, ok := c.events[eventID]; !ok {
		return ErrUnknownEvent
	}
	delete(c.events, eventID)
	return nil
}

// ActiveAt 返回指定时刻每个互斥组里生效的活动。
func (c *EventCalendar) ActiveAt(now time.Time) ([]Event, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	activeByGroup := make(map[string]Event)
	for _, event := range c.events {
		if !inWindow(event, now) {
			continue
		}
		current, ok := activeByGroup[event.GroupID]
		if !ok || wins(event, current) {
			activeByGroup[event.GroupID] = event
		}
	}

	active := make([]Event, 0, len(activeByGroup))
	for _, event := range activeByGroup {
		active = append(active, event)
	}
	sort.Slice(active, func(i, j int) bool {
		if active[i].GroupID != active[j].GroupID {
			return active[i].GroupID < active[j].GroupID
		}
		return active[i].EventID < active[j].EventID
	})
	return active, nil
}

// StateAt 返回一条活动在指定时刻的状态。
func (c *EventCalendar) StateAt(eventID string, now time.Time) (EventState, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	event, ok := c.events[eventID]
	if !ok {
		return "", ErrUnknownEvent
	}
	if now.Before(event.Start) {
		return StateScheduled, nil
	}
	if !now.Before(event.End) {
		return StateEnded, nil
	}

	winner, found := c.activeInGroupLocked(event.GroupID, now)
	if found && winner.EventID == eventID {
		return StateActive, nil
	}
	return StateSuspended, nil
}

// Get 返回一条活动。
func (c *EventCalendar) Get(eventID string) (Event, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	event, ok := c.events[eventID]
	return event, ok
}

// List 返回全部活动。
func (c *EventCalendar) List() []Event {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.listSortedLocked()
}

// Upcoming 返回起始时间落在给定区间内的活动。
func (c *EventCalendar) Upcoming(from, to time.Time) ([]Event, error) {
	if !from.Before(to) {
		return nil, ErrInvalidInput
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	upcoming := make([]Event, 0)
	for _, event := range c.events {
		if !event.Start.Before(from) && event.Start.Before(to) {
			upcoming = append(upcoming, event)
		}
	}
	sortEventsByStart(upcoming)
	return upcoming, nil
}

// Count 返回已排期的活动数量。
func (c *EventCalendar) Count() int {
	c.mu.Lock()
	defer c.mu.Unlock()

	return len(c.events)
}

// Snapshot 导出一份日历快照。
func (c *EventCalendar) Snapshot() CalendarSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()

	events := make([]Event, 0, len(c.events))
	for _, event := range c.events {
		events = append(events, event)
	}
	sort.Slice(events, func(i, j int) bool {
		return events[i].EventID < events[j].EventID
	})
	return CalendarSnapshot{Version: 1, Events: events}
}

// Restore 用快照替换整份日历。
func (c *EventCalendar) Restore(snap CalendarSnapshot) error {
	if snap.Version != 1 {
		return fmt.Errorf("%w: unsupported version %d", ErrInvalidSnapshot, snap.Version)
	}

	next := make(map[string]Event, len(snap.Events))
	for _, event := range snap.Events {
		if event.EventID == "" || event.GroupID == "" || event.Priority < 0 ||
			event.Start.IsZero() || !event.Start.Before(event.End) {
			return fmt.Errorf("%w: invalid event %q", ErrInvalidSnapshot, event.EventID)
		}
		if _, ok := next[event.EventID]; ok {
			return fmt.Errorf("%w: duplicate event %q", ErrInvalidSnapshot, event.EventID)
		}
		for _, existing := range next {
			if existing.GroupID == event.GroupID &&
				existing.Priority == event.Priority &&
				windowsOverlap(event.Start, event.End, existing.Start, existing.End) {
				return fmt.Errorf("%w: event %q conflicts with %q",
					ErrInvalidSnapshot, event.EventID, existing.EventID)
			}
		}
		next[event.EventID] = event
	}

	c.mu.Lock()
	c.events = next
	c.mu.Unlock()
	return nil
}

func windowsOverlap(startA, endA, startB, endB time.Time) bool {
	return startA.Before(endB) && startB.Before(endA)
}

func inWindow(event Event, now time.Time) bool {
	return !now.Before(event.Start) && now.Before(event.End)
}

func wins(candidate, current Event) bool {
	if candidate.Priority != current.Priority {
		return candidate.Priority > current.Priority
	}
	return candidate.EventID < current.EventID
}

func (c *EventCalendar) activeInGroupLocked(groupID string, now time.Time) (Event, bool) {
	var winner Event
	found := false
	for _, event := range c.events {
		if event.GroupID != groupID || !inWindow(event, now) {
			continue
		}
		if !found || wins(event, winner) {
			winner = event
			found = true
		}
	}
	return winner, found
}

func (c *EventCalendar) listSortedLocked() []Event {
	events := make([]Event, 0, len(c.events))
	for _, event := range c.events {
		events = append(events, event)
	}
	sortEventsByStart(events)
	return events
}

func sortEventsByStart(events []Event) {
	sort.Slice(events, func(i, j int) bool {
		if !events[i].Start.Equal(events[j].Start) {
			return events[i].Start.Before(events[j].Start)
		}
		return events[i].EventID < events[j].EventID
	})
}
