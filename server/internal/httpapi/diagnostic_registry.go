package httpapi

import (
	"sync"
	"time"
)

// diagnosticRegistry retains a bounded, short-lived set of server-issued IDs.
type diagnosticRegistry struct {
	mu      sync.Mutex
	entries [4096]diagnosticEntry
	next    int
}
type diagnosticEntry struct {
	id string
	at time.Time
}

func (r *diagnosticRegistry) add(id string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.entries[r.next] = diagnosticEntry{id: id, at: time.Now()}
	r.next = (r.next + 1) % len(r.entries)
}
func (r *diagnosticRegistry) contains(id string) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	cutoff := time.Now().Add(-5 * time.Minute)
	for _, entry := range r.entries {
		if entry.id == id && entry.at.After(cutoff) {
			return true
		}
	}
	return false
}
