package plugin

import (
	"fmt"
	"log"
	"sync"
	"time"
)

type Subscription struct {
	PluginName string
	EventTypes map[EventType]bool
}

type eventEntry struct {
	event     *EventData
	timestamp time.Time
}

type EventBus struct {
	mu            sync.RWMutex
	subscriptions map[EventType][]*PluginProcess
	pluginByEvent map[EventType]map[string]*PluginProcess

	history   []eventEntry
	maxHistory int

	stats      EventBusStats
	statsLock  sync.RWMutex
}

type EventBusStats struct {
	EventsPublished  int64
	EventsCancelled  int64
	HistorySize      int
	PluginCount      int
}

func NewEventBus(maxHistory int) *EventBus {
	if maxHistory <= 0 {
		maxHistory = 1000
	}
	return &EventBus{
		subscriptions: make(map[EventType][]*PluginProcess),
		pluginByEvent: make(map[EventType]map[string]*PluginProcess),
		maxHistory:    maxHistory,
	}
}

func (b *EventBus) Subscribe(plugin *PluginProcess, eventTypes []EventType) {
	b.mu.Lock()
	defer b.mu.Unlock()

	for _, et := range eventTypes {
		b.subscriptions[et] = append(b.subscriptions[et], plugin)
		if b.pluginByEvent[et] == nil {
			b.pluginByEvent[et] = make(map[string]*PluginProcess)
		}
		b.pluginByEvent[et][plugin.Name] = plugin
	}
}

func (b *EventBus) UnsubscribeAll(plugin *PluginProcess) {
	b.mu.Lock()
	defer b.mu.Unlock()

	for et, plugins := range b.subscriptions {
		filtered := make([]*PluginProcess, 0, len(plugins))
		for _, p := range plugins {
			if p.Name != plugin.Name {
				filtered = append(filtered, p)
			}
		}
		b.subscriptions[et] = filtered
		if b.pluginByEvent[et] != nil {
			delete(b.pluginByEvent[et], plugin.Name)
		}
	}
}

func (b *EventBus) Publish(event *EventData) *PublishResult {
	b.statsLock.Lock()
	b.stats.EventsPublished++
	b.statsLock.Unlock()

	b.recordHistory(event)

	b.mu.RLock()
	subs := b.subscriptions[event.Type]
	b.mu.RUnlock()

	result := &PublishResult{
		Event:     event,
		Allow:     true,
		StartedAt: time.Now(),
	}

	if len(subs) == 0 {
		return result
	}

	type responsePair struct {
		pluginName string
		resp       *PluginResponse
		err        error
	}

	responses := make([]responsePair, 0, len(subs))
	var mu sync.Mutex
	var wg sync.WaitGroup

	for _, plugin := range subs {
		wg.Add(1)
		go func(p *PluginProcess) {
			defer wg.Done()
			resp, err := p.SendEvent(event)
			mu.Lock()
			responses = append(responses, responsePair{p.Name, resp, err})
			mu.Unlock()
		}(plugin)
	}

	wg.Wait()

	for _, rp := range responses {
		if rp.err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("插件[%s]错误: %v", rp.pluginName, rp.err))
			continue
		}
		if rp.resp == nil {
			continue
		}

		result.Responses = append(result.Responses, *rp.resp)

		if rp.resp.Cancel {
			result.Allow = false
			result.CancelReason = rp.resp.Reason
			b.statsLock.Lock()
			b.stats.EventsCancelled++
			b.statsLock.Unlock()
		}
	}

	result.CompletedAt = time.Now()
	return result
}

func (b *EventBus) PublishAsync(event *EventData) {
	go func() {
		result := b.Publish(event)
		if !result.Allow && result.CancelReason != nil {
			log.Printf("[Plugin] 事件 %s 被异步取消: %s", event.Type, *result.CancelReason)
		}
	}()
}

func (b *EventBus) recordHistory(event *EventData) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.history = append(b.history, eventEntry{
		event:     event,
		timestamp: time.Now(),
	})

	if len(b.history) > b.maxHistory {
		b.history = b.history[len(b.history)-b.maxHistory:]
	}
}

func (b *EventBus) GetHistory() []eventEntry {
	b.mu.RLock()
	defer b.mu.RUnlock()

	result := make([]eventEntry, len(b.history))
	copy(result, b.history)
	return result
}

func (b *EventBus) GetStats() EventBusStats {
	b.statsLock.RLock()
	defer b.statsLock.RUnlock()

	b.mu.RLock()
	b.stats.HistorySize = len(b.history)
	b.stats.PluginCount = 0
	seen := make(map[string]bool)
	for _, plugins := range b.subscriptions {
		for _, p := range plugins {
			if !seen[p.Name] {
				seen[p.Name] = true
				b.stats.PluginCount++
			}
		}
	}
	b.mu.RUnlock()

	return b.stats
}

type PublishResult struct {
	Event        *EventData
	Allow        bool
	CancelReason *string
	Responses    []PluginResponse
	Errors       []string
	StartedAt    time.Time
	CompletedAt  time.Time
}

func (r *PublishResult) Duration() time.Duration {
	return r.CompletedAt.Sub(r.StartedAt)
}

func (r *PublishResult) String() string {
	if r.Allow {
		return fmt.Sprintf("事件[%s] 已允许 (耗时:%v, 响应:%d)", r.Event.Type, r.Duration(), len(r.Responses))
	}
	reason := "未指定原因"
	if r.CancelReason != nil {
		reason = *r.CancelReason
	}
	return fmt.Sprintf("事件[%s] 已取消: %s", r.Event.Type, reason)
}