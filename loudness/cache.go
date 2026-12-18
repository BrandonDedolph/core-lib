// SPDX-License-Identifier: Apache-2.0

package loudness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Cache keeps measurements between syncs, keyed by the file's absolute path
// and checked against its size and modification time, so a library is
// measured once and a re-sync measures only what changed. A nil *Cache is
// valid and caches nothing.
type Cache struct {
	path    string
	mu      sync.Mutex
	entries map[string]cacheEntry
	dirty   bool
}

type cacheEntry struct {
	Size    int64       `json:"size"`
	ModTime int64       `json:"mtime"` // UnixNano
	M       Measurement `json:"m"`
}

// cacheVersion is in the file name: a change to what a Measurement means
// starts a new cache rather than trusting the old one.
const cacheVersion = 1

// DefaultCachePath is where the command line and the apps keep the cache:
// core/loudness-v1.json under the user's cache directory.
func DefaultCachePath() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "core", "loudness-v1.json"), nil
}

// OpenCache loads the cache at path. A missing or unreadable file is an
// empty cache, not an error: the worst it costs is measuring again.
func OpenCache(path string) *Cache {
	c := &Cache{path: path, entries: map[string]cacheEntry{}}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &c.entries)
	}
	return c
}

// Measure returns the file's measurement, from the cache when the file has
// not changed since it was measured.
func (c *Cache) Measure(path string) (Measurement, error) {
	st, err := os.Stat(path)
	if err != nil {
		return Measurement{}, err
	}
	key, _ := filepath.Abs(path)
	if c != nil {
		c.mu.Lock()
		e, ok := c.entries[key]
		c.mu.Unlock()
		if ok && e.Size == st.Size() && e.ModTime == st.ModTime().UnixNano() {
			return e.M, nil
		}
	}
	m, err := File(path)
	if err != nil {
		return m, err
	}
	if c != nil {
		c.mu.Lock()
		c.entries[key] = cacheEntry{Size: st.Size(), ModTime: st.ModTime().UnixNano(), M: m}
		c.dirty = true
		c.mu.Unlock()
	}
	return m, nil
}

// Save writes the cache back, through a temporary file and a rename, when
// anything was added. Entries are never dropped for a file that is not there
// now: a library on a drive that is not plugged in is still the library.
func (c *Cache) Save() error {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.dirty {
		return nil
	}
	b, err := json.Marshal(c.entries)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil {
		return err
	}
	tmp := c.path + ".tmp-" + time.Now().Format("150405.000000000")
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, c.path); err != nil {
		os.Remove(tmp)
		return err
	}
	c.dirty = false
	return nil
}
