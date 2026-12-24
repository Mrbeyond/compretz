// Package download provides short-lived in-memory downloadable assets.
package download

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

// Entry is one downloadable response payload.
type Entry struct {
	Filename    string
	ContentType string
	Data        []byte
	ExpiresAt   time.Time
}

// Store is a synchronized, expiring download token store.
type Store struct {
	mu      sync.Mutex
	entries map[string]Entry
}

// New creates an empty download store.
func New() *Store {
	return &Store{entries: make(map[string]Entry)}
}

// Put stores data with an expiring unique token.
func (s *Store) Put(filename, contentType string, data []byte, ttl time.Duration) (string, error) {
	token := make([]byte, 16)
	if _, err := rand.Read(token); err != nil {
		return "", err
	}
	id := hex.EncodeToString(token)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepLocked(time.Now())
	s.entries[id] = Entry{
		Filename:    filename,
		ContentType: contentType,
		Data:        data,
		ExpiresAt:   time.Now().Add(ttl),
	}
	return id, nil
}

// Get retrieves an entry without consuming it.
func (s *Store) Get(id string) (Entry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepLocked(time.Now())
	entry, ok := s.entries[id]
	return entry, ok
}

func (s *Store) sweepLocked(now time.Time) {
	for id, entry := range s.entries {
		if now.After(entry.ExpiresAt) {
			delete(s.entries, id)
		}
	}
}
