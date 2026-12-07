package wakeup

import (
	"slices"
	"testing"
)

func TestHub_TopicsCollectUntilTake(t *testing.T) {
	var h Hub
	a, b := h.Subscribe(), h.Subscribe()
	h.Wake("r:hours", "m:TKT-1")
	h.Wake("r:hours")
	for _, s := range []*Sub{a, b} {
		select {
		case <-s.C():
		default:
			t.Fatal("no signal")
		}
		got := s.Take()
		slices.Sort(got)
		if !slices.Equal(got, []string{"m:TKT-1", "r:hours"}) {
			t.Fatalf("Take = %v", got)
		}
		if len(s.Take()) != 0 {
			t.Fatal("Take did not clear")
		}
	}
	b.Cancel()
	b.Cancel()
	h.Wake("g")
	if got := a.Take(); !slices.Equal(got, []string{"g"}) {
		t.Fatalf("a = %v", got)
	}
	if got := b.Take(); len(got) != 0 {
		t.Fatalf("cancelled b = %v", got)
	}
	var nilHub *Hub
	nilHub.Wake("x")
	h.Wake()
}
