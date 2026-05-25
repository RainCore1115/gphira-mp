package server

import (
	"phira-mp/common"
	"sync"
	"time"
)

const (
	MonitorBufferInterval = 50 * time.Millisecond
	MonitorBufferMaxSize  = 256
)

type MonitorBuffer struct {
	mu       sync.Mutex
	touches  []common.TouchFrame
	judges   []common.JudgeEvent
	onFlush  func(touches []common.TouchFrame, judges []common.JudgeEvent)
	ticker   *time.Ticker
	stopCh   chan struct{}
	stopped  bool
}

func NewMonitorBuffer(onFlush func(touches []common.TouchFrame, judges []common.JudgeEvent)) *MonitorBuffer {
	mb := &MonitorBuffer{
		touches: make([]common.TouchFrame, 0, MonitorBufferMaxSize),
		judges:  make([]common.JudgeEvent, 0, MonitorBufferMaxSize),
		onFlush: onFlush,
		ticker:  time.NewTicker(MonitorBufferInterval),
		stopCh:  make(chan struct{}),
	}

	go mb.flushLoop()
	return mb
}

func (mb *MonitorBuffer) AddTouch(frame common.TouchFrame) {
	mb.mu.Lock()
	defer mb.mu.Unlock()

	if mb.stopped {
		return
	}

	mb.touches = append(mb.touches, frame)
	if len(mb.touches) >= MonitorBufferMaxSize {
		mb.forceFlushLocked()
	}
}

func (mb *MonitorBuffer) AddJudge(event common.JudgeEvent) {
	mb.mu.Lock()
	defer mb.mu.Unlock()

	if mb.stopped {
		return
	}

	mb.judges = append(mb.judges, event)
	if len(mb.judges) >= MonitorBufferMaxSize {
		mb.forceFlushLocked()
	}
}

func (mb *MonitorBuffer) Stop() {
	mb.mu.Lock()
	defer mb.mu.Unlock()

	if mb.stopped {
		return
	}
	mb.stopped = true
	close(mb.stopCh)
	mb.ticker.Stop()

	if len(mb.touches) > 0 || len(mb.judges) > 0 {
		mb.flushLocked()
	}
}

func (mb *MonitorBuffer) flushLoop() {
	for {
		select {
		case <-mb.ticker.C:
			mb.mu.Lock()
			if !mb.stopped {
				if len(mb.touches) > 0 || len(mb.judges) > 0 {
					mb.flushLocked()
				}
			}
			mb.mu.Unlock()
		case <-mb.stopCh:
			return
		}
	}
}

func (mb *MonitorBuffer) flushLocked() {
	if mb.onFlush == nil {
		mb.touches = mb.touches[:0]
		mb.judges = mb.judges[:0]
		return
	}

	touches := mb.touches
	judges := mb.judges
	mb.touches = make([]common.TouchFrame, 0, MonitorBufferMaxSize)
	mb.judges = make([]common.JudgeEvent, 0, MonitorBufferMaxSize)

	mb.onFlush(touches, judges)
}

func (mb *MonitorBuffer) forceFlushLocked() {
	mb.flushLocked()
}