package media

import (
	"container/list"
	"sync"
	"time"
)

type CachedImage struct {
	Data        []byte
	ContentType string
	StoredAt    time.Time
}

type cacheEntry struct {
	key       string
	image     CachedImage
	expiresAt time.Time
	tags      []string
	size      int64
}

// MemoryCache is a bounded, strictly in-memory LRU cache with TTL and tag invalidation.
// It never writes to disk and is always consulted only AFTER visibility authorization.
type MemoryCache struct {
	mu       sync.Mutex
	maxBytes int64
	ttl      time.Duration
	used     int64
	order    *list.List
	entries  map[string]*list.Element
	tagIndex map[string]map[string]struct{}
	now      func() time.Time
}

func NewMemoryCache(maxBytes int64, ttl time.Duration) *MemoryCache {
	if maxBytes < 0 {
		maxBytes = 0
	}
	if ttl < 0 {
		ttl = 0
	}
	return &MemoryCache{
		maxBytes: maxBytes,
		ttl:      ttl,
		order:    list.New(),
		entries:  make(map[string]*list.Element),
		tagIndex: make(map[string]map[string]struct{}),
		now:      time.Now,
	}
}

func (c *MemoryCache) Configure(maxBytes int64, ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if maxBytes < 0 {
		maxBytes = 0
	}
	if ttl < 0 {
		ttl = 0
	}
	c.maxBytes = maxBytes
	c.ttl = ttl
	c.evictLocked()
}

func (c *MemoryCache) Stats() (usedBytes int64, maxBytes int64, itemCount int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.used, c.maxBytes, len(c.entries)
}

func (c *MemoryCache) Get(key string) (CachedImage, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	elem, ok := c.entries[key]
	if !ok {
		return CachedImage{}, false
	}
	entry := elem.Value.(*cacheEntry)
	if !entry.expiresAt.IsZero() && c.now().After(entry.expiresAt) {
		c.removeElementLocked(elem)
		return CachedImage{}, false
	}
	c.order.MoveToFront(elem)
	return entry.image, true
}

func (c *MemoryCache) Set(key string, img CachedImage, tags ...string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	size := int64(len(img.Data))
	if c.maxBytes <= 0 || size <= 0 || size > c.maxBytes {
		return
	}
	if existing, ok := c.entries[key]; ok {
		c.removeElementLocked(existing)
	}
	copied := make([]byte, len(img.Data))
	copy(copied, img.Data)
	img.Data = copied
	if img.StoredAt.IsZero() {
		img.StoredAt = c.now()
	}
	var expiresAt time.Time
	if c.ttl > 0 {
		expiresAt = c.now().Add(c.ttl)
	}
	entry := &cacheEntry{
		key:       key,
		image:     img,
		expiresAt: expiresAt,
		tags:      append([]string(nil), tags...),
		size:      size,
	}
	elem := c.order.PushFront(entry)
	c.entries[key] = elem
	c.used += size
	for _, tag := range entry.tags {
		if tag == "" {
			continue
		}
		set, ok := c.tagIndex[tag]
		if !ok {
			set = make(map[string]struct{})
			c.tagIndex[tag] = set
		}
		set[key] = struct{}{}
	}
	c.evictLocked()
}

func (c *MemoryCache) InvalidateKey(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if elem, ok := c.entries[key]; ok {
		c.removeElementLocked(elem)
	}
}

func (c *MemoryCache) InvalidateTag(tag string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	keys, ok := c.tagIndex[tag]
	if !ok {
		return
	}
	keyList := make([]string, 0, len(keys))
	for k := range keys {
		keyList = append(keyList, k)
	}
	for _, k := range keyList {
		if elem, exists := c.entries[k]; exists {
			c.removeElementLocked(elem)
		}
	}
}

func (c *MemoryCache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.order.Init()
	c.entries = make(map[string]*list.Element)
	c.tagIndex = make(map[string]map[string]struct{})
	c.used = 0
}

func (c *MemoryCache) evictLocked() {
	for c.used > c.maxBytes && c.order.Len() > 0 {
		back := c.order.Back()
		if back == nil {
			break
		}
		c.removeElementLocked(back)
	}
}

func (c *MemoryCache) removeElementLocked(elem *list.Element) {
	entry := elem.Value.(*cacheEntry)
	c.order.Remove(elem)
	delete(c.entries, entry.key)
	c.used -= entry.size
	if c.used < 0 {
		c.used = 0
	}
	for _, tag := range entry.tags {
		if set, ok := c.tagIndex[tag]; ok {
			delete(set, entry.key)
			if len(set) == 0 {
				delete(c.tagIndex, tag)
			}
		}
	}
}
