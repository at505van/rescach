package main

import (
	"testing"
	"time"
)

func TestParseTTLTrimsSpace(t *testing.T) {
	got, err := ParseTTL("  15m ")
	if err != nil {
		t.Fatalf("ParseTTL with padding: %v", err)
	}
	if got != 15*time.Minute {
		t.Fatalf("got %v, want 15m", got)
	}
}
