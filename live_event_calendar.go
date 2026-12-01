package task

import (
	"errors"
	"sync"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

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
	return nil, errNotImplemented
}

// Schedule 排入一条活动。
func (c *EventCalendar) Schedule(spec EventSpec) error {
	return errNotImplemented
}

// Cancel 撤下一条活动。
func (c *EventCalendar) Cancel(eventID string) error {
	return errNotImplemented
}

// ActiveAt 返回指定时刻每个互斥组里生效的活动。
func (c *EventCalendar) ActiveAt(now time.Time) ([]Event, error) {
	return nil, errNotImplemented
}

// StateAt 返回一条活动在指定时刻的状态。
func (c *EventCalendar) StateAt(eventID string, now time.Time) (EventState, error) {
	return "", errNotImplemented
}

// Get 返回一条活动。
func (c *EventCalendar) Get(eventID string) (Event, bool) {
	return Event{}, false
}

// List 返回全部活动。
func (c *EventCalendar) List() []Event {
	return nil
}

// Upcoming 返回起始时间落在给定区间内的活动。
func (c *EventCalendar) Upcoming(from, to time.Time) ([]Event, error) {
	return nil, errNotImplemented
}

// Count 返回已排期的活动数量。
func (c *EventCalendar) Count() int {
	return 0
}

// Snapshot 导出一份日历快照。
func (c *EventCalendar) Snapshot() CalendarSnapshot {
	return CalendarSnapshot{}
}

// Restore 用快照替换整份日历。
func (c *EventCalendar) Restore(snap CalendarSnapshot) error {
	return errNotImplemented
}
