package server

import (
	"container/list"
	"encoding/json"
	"os"
	"sync"
	"time"
)

type CacheEntry struct {
	Key       string
	Value     json.RawMessage
	ExpiresAt time.Time
	Size      int64
}

type Cache struct {
	mu       sync.RWMutex
	entries  map[string]*list.Element
	lruList  *list.List
	maxSize  int64
	size     int64
	diskPath string
	onEvict  func(key string, value json.RawMessage)
}

type cacheItem struct {
	Key        string
	Value      json.RawMessage
	ExpiresAt  int64
	AccessTime int64
}

func NewCache(maxSize int64, diskPath string) *Cache {
	c := &Cache{
		entries:  make(map[string]*list.Element),
		lruList:  list.New(),
		maxSize:  maxSize,
		diskPath: diskPath,
	}

	if diskPath != "" {
		c.loadFromDisk()
	}

	go c.cleanupLoop()
	return c
}

func (c *Cache) Get(key string) (json.RawMessage, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	elem, ok := c.entries[key]
	if !ok {
		return nil, false
	}

	entry := elem.Value.(*CacheEntry)
	if time.Now().After(entry.ExpiresAt) {
		c.removeElement(elem)
		return nil, false
	}

	c.lruList.MoveToFront(elem)
	return entry.Value, true
}

func (c *Cache) Set(key string, value json.RawMessage, ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if elem, ok := c.entries[key]; ok {
		c.lruList.MoveToFront(elem)
		entry := elem.Value.(*CacheEntry)
		entry.Value = value
		entry.ExpiresAt = time.Now().Add(ttl)
		return
	}

	entry := &CacheEntry{
		Key:       key,
		Value:     value,
		ExpiresAt: time.Now().Add(ttl),
		Size:      int64(len(value)),
	}

	for c.size+entry.Size > c.maxSize && c.lruList.Len() > 0 {
		c.evictOldest()
	}

	elem := c.lruList.PushFront(entry)
	c.entries[key] = elem
	c.size += entry.Size
}

func (c *Cache) SetBytes(key string, value []byte, ttl time.Duration) {
	raw := json.RawMessage(value)
	c.Set(key, raw, ttl)
}

func (c *Cache) GetBytes(key string) ([]byte, bool) {
	raw, ok := c.Get(key)
	if !ok {
		return nil, false
	}
	return []byte(raw), true
}

func (c *Cache) Delete(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if elem, ok := c.entries[key]; ok {
		c.removeElement(elem)
	}
}

func (c *Cache) Stats() map[string]interface{} {
	c.mu.RLock()
	defer c.mu.RUnlock()

	return map[string]interface{}{
		"entries":  len(c.entries),
		"size":     c.size,
		"max_size": c.maxSize,
	}
}

func (c *Cache) removeElement(elem *list.Element) {
	c.lruList.Remove(elem)
	entry := elem.Value.(*CacheEntry)
	delete(c.entries, entry.Key)
	c.size -= entry.Size

	if c.onEvict != nil {
		c.onEvict(entry.Key, entry.Value)
	}
}

func (c *Cache) evictOldest() {
	elem := c.lruList.Back()
	if elem != nil {
		c.removeElement(elem)
	}
}

func (c *Cache) SaveToDisk() error {
	if c.diskPath == "" {
		return nil
	}

	c.mu.RLock()
	items := make([]cacheItem, 0, len(c.entries))
	for _, elem := range c.entries {
		entry := elem.Value.(*CacheEntry)
		if time.Now().Before(entry.ExpiresAt) {
			items = append(items, cacheItem{
				Key:        entry.Key,
				Value:      entry.Value,
				ExpiresAt:  entry.ExpiresAt.Unix(),
				AccessTime: time.Now().Unix(),
			})
		}
	}
	c.mu.RUnlock()

	data, err := json.Marshal(items)
	if err != nil {
		return err
	}

	return os.WriteFile(c.diskPath, data, 0644)
}

func (c *Cache) loadFromDisk() {
	data, err := os.ReadFile(c.diskPath)
	if err != nil {
		return
	}

	var items []cacheItem
	if err := json.Unmarshal(data, &items); err != nil {
		return
	}

	now := time.Now()
	for _, item := range items {
		expiresAt := time.Unix(item.ExpiresAt, 0)
		if now.Before(expiresAt) {
			c.Set(item.Key, item.Value, expiresAt.Sub(now))
		}
	}
}

func (c *Cache) cleanupLoop() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()

	for range ticker.C {
		c.cleanup()
	}
}

func (c *Cache) cleanup() {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := time.Now()
	for _, elem := range c.entries {
		entry := elem.Value.(*CacheEntry)
		if now.After(entry.ExpiresAt) {
			c.removeElement(elem)
		}
	}
}

type CacheWithTTL struct {
	cache *Cache
	ttl   time.Duration
}

func NewCacheWithTTL(maxSize int64, ttl time.Duration, diskPath string) *CacheWithTTL {
	return &CacheWithTTL{
		cache: NewCache(maxSize, diskPath),
		ttl:   ttl,
	}
}

func (c *CacheWithTTL) Get(key string) (json.RawMessage, bool) {
	return c.cache.Get(key)
}

func (c *CacheWithTTL) Set(key string, value json.RawMessage) {
	c.cache.Set(key, value, c.ttl)
}

func (c *CacheWithTTL) GetBytes(key string) ([]byte, bool) {
	return c.cache.GetBytes(key)
}

func (c *CacheWithTTL) SetBytes(key string, value []byte) {
	c.cache.SetBytes(key, value, c.ttl)
}

func (c *CacheWithTTL) Delete(key string) {
	c.cache.Delete(key)
}

func (c *CacheWithTTL) Stats() map[string]interface{} {
	return c.cache.Stats()
}