package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ErrMiss is returned when no live entry exists for a key.
var ErrMiss = errors.New("cache miss")

// RequestKey identifies a cached response by method, URL and Accept header.
type RequestKey struct {
	Method string
	URL    string
	Accept string
}

// Hash returns a short stable digest used as the on-disk file name.
func (k RequestKey) Hash() string {
	h := sha256.New()
	h.Write([]byte(strings.ToUpper(strings.TrimSpace(k.Method))))
	h.Write([]byte{0})
	h.Write([]byte(strings.TrimSpace(k.URL)))
	h.Write([]byte{0})
	h.Write([]byte(strings.TrimSpace(k.Accept)))
	return hex.EncodeToString(h.Sum(nil))[:32]
}

// Entry is one cached JSON response.
type Entry struct {
	Key         string    `json:"key"`
	Method      string    `json:"method"`
	URL         string    `json:"url"`
	Status      int       `json:"status"`
	ContentType string    `json:"content_type"`
	Body        string    `json:"body"`
	StoredAt    time.Time `json:"stored_at"`
	TTLSeconds  int64     `json:"ttl_seconds"`
}

// Expired reports whether the entry is past its TTL at now. A non-positive
// TTL means the entry never expires on its own.
func (e Entry) Expired(now time.Time) bool {
	if e.TTLSeconds <= 0 {
		return false
	}
	return !now.Before(e.StoredAt.Add(time.Duration(e.TTLSeconds) * time.Second))
}

// Store keeps entries as individual JSON files inside one directory.
type Store struct {
	mu  sync.Mutex
	dir string
	ttl time.Duration
}

// NewStore creates dir when needed and returns a store that stamps new
// entries with ttl.
func NewStore(dir string, ttl time.Duration) (*Store, error) {
	if dir == "" {
		return nil, errors.New("cache directory is required")
	}
	if ttl <= 0 {
		return nil, errors.New("ttl must be positive")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create cache dir: %w", err)
	}
	return &Store{dir: dir, ttl: ttl}, nil
}

func (s *Store) file(key string) string {
	return filepath.Join(s.dir, key+".json")
}

// Put writes the entry, filling in the stored-at stamp and TTL when empty.
func (s *Store) Put(e Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.Key == "" {
		return errors.New("entry key is required")
	}
	if e.StoredAt.IsZero() {
		e.StoredAt = time.Now().UTC()
	}
	if e.TTLSeconds == 0 {
		e.TTLSeconds = int64(s.ttl / time.Second)
	}
	raw, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return fmt.Errorf("encode entry: %w", err)
	}
	tmp := s.file(e.Key) + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o644); err != nil {
		return fmt.Errorf("write entry: %w", err)
	}
	if err := os.Rename(tmp, s.file(e.Key)); err != nil {
		return fmt.Errorf("commit entry: %w", err)
	}
	return nil
}

// Get returns a live entry and removes it when the TTL has passed.
func (s *Store) Get(key string, now time.Time) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := os.ReadFile(s.file(key))
	if errors.Is(err, os.ErrNotExist) {
		return Entry{}, ErrMiss
	}
	if err != nil {
		return Entry{}, fmt.Errorf("read entry: %w", err)
	}
	var e Entry
	if err := json.Unmarshal(raw, &e); err != nil {
		return Entry{}, fmt.Errorf("decode entry: %w", err)
	}
	if e.Expired(now) {
		_ = os.Remove(s.file(key))
		return Entry{}, ErrMiss
	}
	return e, nil
}

// List returns live entries sorted by URL and then method.
func (s *Store) List(now time.Time) ([]Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := s.scan()
	if err != nil {
		return nil, err
	}
	live := entries[:0]
	for _, e := range entries {
		if !e.Expired(now) {
			live = append(live, e)
		}
	}
	return live, nil
}

// Evict removes every expired entry and reports how many files it deleted.
func (s *Store) Evict(now time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := s.scan()
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, e := range entries {
		if !e.Expired(now) {
			continue
		}
		if err := os.Remove(s.file(e.Key)); err == nil {
			removed++
		}
	}
	return removed, nil
}

func (s *Store) scan() ([]Entry, error) {
	names, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, fmt.Errorf("list cache dir: %w", err)
	}
	entries := make([]Entry, 0, len(names))
	for _, name := range names {
		if name.IsDir() || !strings.HasSuffix(name.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(s.dir, name.Name()))
		if err != nil {
			continue
		}
		var e Entry
		if err := json.Unmarshal(raw, &e); err != nil {
			continue
		}
		entries = append(entries, e)
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].URL != entries[j].URL {
			return entries[i].URL < entries[j].URL
		}
		return entries[i].Method < entries[j].Method
	})
	return entries, nil
}

// ParseTTL accepts Go durations such as 90s or 1h30m and bare seconds.
func ParseTTL(raw string) (time.Duration, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, errors.New("ttl must not be empty")
	}
	if secs, err := strconv.Atoi(raw); err == nil {
		if secs <= 0 {
			return 0, fmt.Errorf("ttl must be positive, got %q", raw)
		}
		return time.Duration(secs) * time.Second, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("parse ttl %q: %w", raw, err)
	}
	if d <= 0 {
		return 0, fmt.Errorf("ttl must be positive, got %q", raw)
	}
	return d, nil
}
