package server

import (
	"net"
	"sync"
	"time"
)

type IPBlacklist struct {
	mu           sync.RWMutex
	failCounts   map[string]*ipFailRecord
	blocks       map[string]time.Time
	maxFails     int
	banMinutes   int
	cleanupTimer *time.Ticker
	stopCh       chan struct{}
}

type ipFailRecord struct {
	count       int
	firstFail   time.Time
	lastFail    time.Time
	blockExpiry time.Time
}

func NewIPBlacklist(maxFails int, banMinutes int) *IPBlacklist {
	bl := &IPBlacklist{
		failCounts: make(map[string]*ipFailRecord),
		blocks:     make(map[string]time.Time),
		maxFails:   maxFails,
		banMinutes: banMinutes,
		cleanupTimer: time.NewTicker(5 * time.Minute),
		stopCh:     make(chan struct{}),
	}

	go bl.cleanupLoop()
	return bl
}

func (bl *IPBlacklist) Stop() {
	close(bl.stopCh)
	bl.cleanupTimer.Stop()
}

func (bl *IPBlacklist) RecordFailure(ip string) bool {
	bl.mu.Lock()
	defer bl.mu.Unlock()

	now := time.Now()
	rec, exists := bl.failCounts[ip]

	if !exists {
		bl.failCounts[ip] = &ipFailRecord{
			count:     1,
			firstFail: now,
			lastFail:  now,
		}
		return false
	}

	if now.After(rec.blockExpiry) && !rec.blockExpiry.IsZero() {
		rec.count = 1
		rec.firstFail = now
		rec.lastFail = now
		rec.blockExpiry = time.Time{}
		delete(bl.blocks, ip)
		return false
	}

	if now.Sub(rec.firstFail) > 5*time.Minute {
		rec.count = 1
		rec.firstFail = now
		rec.lastFail = now
		return false
	}

	rec.count++
	rec.lastFail = now

	if rec.count >= bl.maxFails {
		blockUntil := now.Add(time.Duration(bl.banMinutes) * time.Minute)
		rec.blockExpiry = blockUntil
		bl.blocks[ip] = blockUntil
		return true
	}

	return false
}

func (bl *IPBlacklist) RecordSuccess(ip string) {
	bl.mu.Lock()
	defer bl.mu.Unlock()

	delete(bl.failCounts, ip)
	delete(bl.blocks, ip)
}

func (bl *IPBlacklist) IsBlocked(ip string) bool {
	bl.mu.RLock()
	defer bl.mu.RUnlock()

	if blockedUntil, ok := bl.blocks[ip]; ok {
		if time.Now().Before(blockedUntil) {
			return true
		}
	}
	return false
}

func (bl *IPBlacklist) IsBlockedConn(conn net.Conn) bool {
	host, _, err := net.SplitHostPort(conn.RemoteAddr().String())
	if err != nil {
		return false
	}
	return bl.IsBlocked(host)
}

func (bl *IPBlacklist) GetRemainingBan(ip string) time.Duration {
	bl.mu.RLock()
	defer bl.mu.RUnlock()

	if blockedUntil, ok := bl.blocks[ip]; ok {
		remaining := blockedUntil.Sub(time.Now())
		if remaining > 0 {
			return remaining
		}
	}
	return 0
}

func (bl *IPBlacklist) ManualBan(ip string, duration time.Duration) {
	bl.mu.Lock()
	defer bl.mu.Unlock()

	blockUntil := time.Now().Add(duration)
	bl.blocks[ip] = blockUntil
	bl.failCounts[ip] = &ipFailRecord{
		count:       bl.maxFails,
		firstFail:   time.Now(),
		lastFail:    time.Now(),
		blockExpiry: blockUntil,
	}
}

func (bl *IPBlacklist) ManualUnban(ip string) {
	bl.mu.Lock()
	defer bl.mu.Unlock()

	delete(bl.blocks, ip)
	if rec, ok := bl.failCounts[ip]; ok {
		rec.blockExpiry = time.Time{}
		rec.count = 0
	}
}

func (bl *IPBlacklist) GetAllBlocks() []string {
	bl.mu.RLock()
	defer bl.mu.RUnlock()

	result := make([]string, 0, len(bl.blocks))
	now := time.Now()
	for ip, blockedUntil := range bl.blocks {
		if now.Before(blockedUntil) {
			result = append(result, ip)
		}
	}
	return result
}

func (bl *IPBlacklist) cleanupLoop() {
	for {
		select {
		case <-bl.cleanupTimer.C:
			bl.cleanup()
		case <-bl.stopCh:
			return
		}
	}
}

func (bl *IPBlacklist) cleanup() {
	bl.mu.Lock()
	defer bl.mu.Unlock()

	now := time.Now()
	for ip, rec := range bl.failCounts {
		if !rec.blockExpiry.IsZero() && now.After(rec.blockExpiry.Add(10*time.Minute)) {
			delete(bl.failCounts, ip)
			delete(bl.blocks, ip)
		} else if rec.blockExpiry.IsZero() && now.Sub(rec.lastFail) > 10*time.Minute {
			delete(bl.failCounts, ip)
		}
	}
}