package main

import (
	"errors"
	"os"
	"testing"
	"time"
)

func TestRequestKeyHash(t *testing.T) {
	a := RequestKey{Method: "get", URL: "http://127.0.0.1:9090/status", Accept: acceptJSON}
	b := RequestKey{Method: "GET", URL: "http://127.0.0.1:9090/status", Accept: acceptJSON}
	if a.Hash() != b.Hash() {
		t.Fatalf("method case should not change the hash")
	}
	if len(a.Hash()) != 32 {
		t.Fatalf("hash length = %d, want 32", len(a.Hash()))
	}
	c := RequestKey{Method: "GET", URL: "http://127.0.0.1:9090/other", Accept: acceptJSON}
	if a.Hash() == c.Hash() {
		t.Fatalf("different urls should hash differently")
	}
}

func TestParseTTL(t *testing.T) {
	cases := []struct {
		in   string
		want time.Duration
	}{
		{"10m", 10 * time.Minute},
		{"600", 600 * time.Second},
		{"1h30m", 90 * time.Minute},
	}
	for _, tc := range cases {
		got, err := ParseTTL(tc.in)
		if err != nil {
			t.Fatalf("ParseTTL(%q) error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("ParseTTL(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
	for _, bad := range []string{"", "0", "-5s", "soon"} {
		if _, err := ParseTTL(bad); err == nil {
			t.Fatalf("ParseTTL(%q) should fail", bad)
		}
	}
}

func TestStoreExpiry(t *testing.T) {
	store, err := NewStore(t.TempDir(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2024, 3, 1, 12, 0, 0, 0, time.UTC)
	entry := Entry{Key: "abc", Method: "GET", URL: "http://127.0.0.1:9090/status", Status: 200, Body: "{}", StoredAt: now}
	if err := store.Put(entry); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get("abc", now.Add(30*time.Second)); err != nil {
		t.Fatalf("entry should still be live: %v", err)
	}
	if _, err := store.Get("abc", now.Add(2*time.Minute)); !errors.Is(err, ErrMiss) {
		t.Fatalf("expired get error = %v, want ErrMiss", err)
	}
	if _, err := os.Stat(store.file("abc")); !os.IsNotExist(err) {
		t.Fatalf("expired file should be removed, stat error = %v", err)
	}
}

func TestEvictCounts(t *testing.T) {
	store, err := NewStore(t.TempDir(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2024, 4, 2, 8, 0, 0, 0, time.UTC)
	for _, key := range []string{"one", "two"} {
		entry := Entry{Key: key, Method: "GET", URL: "http://127.0.0.1:9090/" + key, Status: 200, Body: "{}", StoredAt: base}
		if err := store.Put(entry); err != nil {
			t.Fatal(err)
		}
	}
	removed, err := store.Evict(base.Add(5 * time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if removed != 2 {
		t.Fatalf("removed = %d, want 2", removed)
	}
	entries, err := store.List(base.Add(5 * time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("list returned %d entries after eviction", len(entries))
	}
}
