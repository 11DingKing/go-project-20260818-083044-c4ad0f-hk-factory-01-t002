package storage

import (
	"sort"
	"strings"
	"sync"
)

// Collection holds the in-memory index for one logical table.
type Collection struct {
	mu      sync.RWMutex
	name    string
	primary map[string]*Record
	indices map[string]*SecondaryIndex
}

// SecondaryIndex maps index values to a set of primary keys.
type SecondaryIndex struct {
	name   string
	values map[string]map[string]bool // value -> set of primary keys
}

func newCollection(name string) *Collection {
	return &Collection{
		name:    name,
		primary: make(map[string]*Record),
		indices: make(map[string]*SecondaryIndex),
	}
}

func (c *Collection) ensureIndex(name string) *SecondaryIndex {
	c.mu.Lock()
	defer c.mu.Unlock()
	idx, ok := c.indices[name]
	if !ok {
		idx = &SecondaryIndex{name: name, values: make(map[string]map[string]bool)}
		c.indices[name] = idx
	}
	return idx
}

// put stores a record and updates all indices.
func (c *Collection) put(rec *Record) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// Remove old record's indices if it existed
	if old, ok := c.primary[rec.Key]; ok && old.Indices != nil {
		for idxName, idxVal := range old.Indices {
			c.removeFromIndexLocked(idxName, idxVal, rec.Key)
		}
	}
	c.primary[rec.Key] = rec
	for idxName, idxVal := range rec.Indices {
		c.addToIndexLocked(idxName, idxVal, rec.Key)
	}
}

func (c *Collection) addToIndexLocked(name, value, key string) {
	idx, ok := c.indices[name]
	if !ok {
		idx = &SecondaryIndex{name: name, values: make(map[string]map[string]bool)}
		c.indices[name] = idx
	}
	set, ok := idx.values[value]
	if !ok {
		set = make(map[string]bool)
		idx.values[value] = set
	}
	set[key] = true
}

func (c *Collection) removeFromIndexLocked(name, value, key string) {
	idx, ok := c.indices[name]
	if !ok {
		return
	}
	set, ok := idx.values[value]
	if !ok {
		return
	}
	delete(set, key)
	if len(set) == 0 {
		delete(idx.values, value)
	}
}

// get retrieves a record by primary key.
func (c *Collection) get(key string) (*Record, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	rec, ok := c.primary[key]
	return rec, ok
}

// delete removes a record and cleans up indices.
func (c *Collection) delete(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	rec, ok := c.primary[key]
	if !ok {
		return false
	}
	if rec.Indices != nil {
		for idxName, idxVal := range rec.Indices {
			c.removeFromIndexLocked(idxName, idxVal, key)
		}
	}
	delete(c.primary, key)
	return true
}

// queryByIndex returns all records matching the given index value.
func (c *Collection) queryByIndex(name, value string) []*Record {
	c.mu.RLock()
	defer c.mu.RUnlock()
	idx, ok := c.indices[name]
	if !ok {
		return nil
	}
	set, ok := idx.values[value]
	if !ok {
		return nil
	}
	result := make([]*Record, 0, len(set))
	for key := range set {
		if rec, ok := c.primary[key]; ok {
			result = append(result, rec)
		}
	}
	return result
}

// queryByPrefix returns records whose primary key starts with prefix.
func (c *Collection) queryByPrefix(prefix string) []*Record {
	c.mu.RLock()
	defer c.mu.RUnlock()
	var result []*Record
	for key, rec := range c.primary {
		if strings.HasPrefix(key, prefix) {
			result = append(result, rec)
		}
	}
	return result
}

// all returns all records in the collection.
func (c *Collection) all() []*Record {
	c.mu.RLock()
	defer c.mu.RUnlock()
	result := make([]*Record, 0, len(c.primary))
	for _, rec := range c.primary {
		result = append(result, rec)
	}
	return result
}

// count returns the number of records.
func (c *Collection) count() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.primary)
}

// sortedKeys returns all keys sorted lexicographically.
func (c *Collection) sortedKeys() []string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	keys := make([]string, 0, len(c.primary))
	for k := range c.primary {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// sortedRecords returns all records sorted by key.
func (c *Collection) sortedRecords() []*Record {
	c.mu.RLock()
	defer c.mu.RUnlock()
	keys := make([]string, 0, len(c.primary))
	for k := range c.primary {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	result := make([]*Record, 0, len(keys))
	for _, k := range keys {
		result = append(result, c.primary[k])
	}
	return result
}

// Name returns the collection name.
func (c *Collection) Name() string { return c.name }

// Size returns the number of records.
func (c *Collection) Size() int { return c.count() }
