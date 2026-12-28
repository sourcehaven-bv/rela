package replica

import (
	"maps"
	"slices"
	"testing"
)

func TestReplica(t *testing.T) {
	base := Fields{"title": "old", "text": "old"}
	local, s, err := (State{}).Receive(nil, base, "1")
	if err != nil || s.Pending(local) {
		t.Fatal(local, s, err)
	}
	local["title"] = "mine"
	remote := Fields{"title": "old", "text": "theirs"}
	local, s, err = s.Receive(local, remote, "2")
	if err != nil || !s.Pending(local) || !maps.Equal(local, Fields{"title": "mine", "text": "theirs"}) {
		t.Fatal(local, s, err)
	}
	sent := maps.Clone(local)
	local["text"] = "still editing"
	s, err = s.Acknowledge("2", sent, "3")
	if err != nil || !s.Pending(local) {
		t.Fatal(s, err)
	}
	if _, err = s.Acknowledge("2", sent, "4"); err == nil {
		t.Fatal("accepted stale acknowledgement")
	}
	remote = Fields{"title": "mine", "text": "conflict"}
	for range 2 {
		local, s, err = s.Receive(local, remote, "4")
		if err != nil || s.Pending(local) || !slices.Equal(s.Conflicts, []string{"text"}) || local["text"] != "still editing" {
			t.Fatal(local, s, err)
		}
	}
	if _, _, err = s.Resolve(local, "3", nil); err == nil {
		t.Fatal("accepted stale conflict choice")
	}
	ours, a, err := s.Resolve(local, "4", nil)
	if err != nil || !a.Pending(ours) {
		t.Fatal(ours, a, err)
	}
	theirs, b, err := s.Resolve(local, "4", []string{"text"})
	if err != nil || b.Pending(theirs) || !maps.Equal(theirs, remote) {
		t.Fatal(theirs, b, err)
	}
	if _, _, err = s.Receive(local, Fields{"title": "partial"}, "5"); err == nil {
		t.Fatal("accepted incomplete snapshot")
	}
}
