package hub

import (
	"testing"
	"time"
)

func TestSlowConsumerNeverBlocks(t *testing.T) {
	h := New(2)
	slow, fast := h.Register(), h.Register()

	done := make(chan struct{})
	go func() {
		for i := 0; i < 100; i++ {
			h.Broadcast(Event{Name: "telemetry"})
			select { // fast drains continuously
			case <-fast.C:
			default:
			}
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Broadcast blocked on slow consumer")
	}
	if slow.Dropped() != 98 {
		t.Fatalf("slow dropped = %d, want 98", slow.Dropped())
	}
	if len(slow.C) != 2 {
		t.Fatalf("slow buffer = %d, want 2", len(slow.C))
	}
}

func TestUnregisterAndClose(t *testing.T) {
	h := New(1)
	a, b := h.Register(), h.Register()
	h.Unregister(a)
	h.Unregister(a) // idempotent
	if _, ok := <-a.C; ok {
		t.Fatal("a.C should be closed")
	}
	if h.Len() != 1 {
		t.Fatalf("len = %d", h.Len())
	}
	h.Close()
	if _, ok := <-b.C; ok {
		t.Fatal("b.C should be closed")
	}
	if h.Register() != nil {
		t.Fatal("register after close should return nil")
	}
	h.Broadcast(Event{}) // no panic
}
