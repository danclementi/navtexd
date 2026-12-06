package catalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"

	"navtex/internal/atomicfile"
)

// PriorityFile holds the operator's priority list of stations in the data directory: the stations that the Timeline tab lists
// before they broadcast (the ones worth listening for).
const PriorityFile = "navtexd_priority.json"

func (c *Catalog) priorityPath() string { return filepath.Join(filepath.Dir(c.path), PriorityFile) }

func (c *Catalog) loadPriority() {
	c.prio = map[string]bool{}
	var f struct {
		Stations []string `json:"stations"`
	}
	if b, err := os.ReadFile(c.priorityPath()); err == nil && json.Unmarshal(b, &f) == nil {
		for _, k := range f.Stations {
			c.prio[k] = true
		}
	}
}

// IsPriority reports whether the station (ID, the place in the table) is on the priority list.
func (c *Catalog) IsPriority(id int) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if id < 1 || id > len(c.tab.Stations) {
		return false
	}
	return c.prio[c.logKey(id-1)]
}

// Priority returns the IDs of the stations on the priority list (a shipped station that the operator deleted is not in the
// table's use, so it is left out).
func (c *Catalog) Priority() []int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := []int{}
	for i := range c.tab.Stations {
		if c.prio[c.logKey(i)] && !c.dead[i] {
			out = append(out, i+1)
		}
	}
	return out
}

// SetPriority puts a station on the priority list or takes it off. The list is kept by the station's key, so it survives a
// change of the table; the keys of stations that are no longer in the table are kept too.
func (c *Catalog) SetPriority(id int, on bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if id < 1 || id > len(c.tab.Stations) {
		return os.ErrNotExist
	}
	next := make(map[string]bool, len(c.prio)+1)
	for k := range c.prio {
		next[k] = true
	}
	k := c.logKey(id - 1)
	if on {
		next[k] = true
	} else {
		delete(next, k)
	}
	keys := make([]string, 0, len(next))
	for k := range next {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	b, _ := json.MarshalIndent(map[string]any{"stations": keys}, "", "  ")
	if err := atomicfile.Write(c.priorityPath(), b, 0o644); err != nil {
		return err
	}
	c.prio = next
	return nil
}
