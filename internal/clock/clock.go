package clock

import (
	"time"
)

// Clock abstracts time so tests can inject deterministic values.
type Clock interface {
	Now() time.Time
	Since(t time.Time) time.Duration
	After(d time.Duration) <-chan time.Time
	NewTicker(d time.Duration) Ticker
	UnixNow() int64
}

// Ticker mirrors time.Ticker but is closeable.
type Ticker interface {
	Chan() <-chan time.Time
	Stop()
}

// Real implementation --------------------------------------------------------

type realClock struct{}

func Real() Clock { return &realClock{} }

func (r *realClock) Now() time.Time                  { return time.Now() }
func (r *realClock) Since(t time.Time) time.Duration { return time.Since(t) }
func (r *realClock) After(d time.Duration) <-chan time.Time {
	return time.After(d)
}
func (r *realClock) UnixNow() int64 { return time.Now().Unix() }

func (r *realClock) NewTicker(d time.Duration) Ticker {
	return &realTicker{t: time.NewTicker(d)}
}

type realTicker struct{ t *time.Ticker }

func (rt *realTicker) Chan() <-chan time.Time { return rt.t.C }
func (rt *realTicker) Stop()                  { rt.t.Stop() }

// Mock implementation -------------------------------------------------------

type Mock struct {
	mu      MockMu
	current time.Time
	tickers []*MockTicker
}

type MockMu struct{}

func NewMock(at time.Time) *Mock {
	return &Mock{current: at}
}

func (m *Mock) Now() time.Time                  { return m.current }
func (m *Mock) Since(t time.Time) time.Duration { return m.current.Sub(t) }
func (m *Mock) UnixNow() int64                  { return m.current.Unix() }

func (m *Mock) After(d time.Duration) <-chan time.Time {
	ch := make(chan time.Time, 1)
	go func() {
		ch <- m.current.Add(d)
		close(ch)
	}()
	return ch
}

func (m *Mock) NewTicker(d time.Duration) Ticker {
	mt := &MockTicker{
		d:     d,
		ch:    make(chan time.Time, 1),
		clock: m,
	}
	return mt
}

// Advance moves the mock clock forward and fires tickers.
func (m *Mock) Advance(d time.Duration) {
	m.current = m.current.Add(d)
	for _, t := range m.tickers {
		t.tryFire(m.current)
	}
}

type MockTicker struct {
	d     time.Duration
	ch    chan time.Time
	clock *Mock
	fired time.Duration
}

func (mt *MockTicker) Chan() <-chan time.Time { return mt.ch }

func (mt *MockTicker) Stop() {
	// no-op for mock; real cleanup handled by GC
}

func (mt *MockTicker) tryFire(now time.Time) {
	elapsed := now.Sub(mt.clock.current.Add(-mt.fired))
	for elapsed >= mt.d {
		select {
		case mt.ch <- now:
		default:
		}
		mt.fired += mt.d
		elapsed -= mt.d
	}
}
