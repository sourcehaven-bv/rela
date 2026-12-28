package replica

import (
	"encoding/json"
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

func TestRevisionCheckpoint(t *testing.T) {
	const checkpoint = `{"base":{"title":"a","text":"b"},"token":"v1"}`
	var state State
	if err := json.Unmarshal([]byte(checkpoint), &state); err != nil || state.Revision != "v1" {
		t.Fatal(state, err)
	}
	data, err := json.Marshal(state)
	var saved struct {
		Revision string `json:"token"`
	}
	if err != nil || json.Unmarshal(data, &saved) != nil || saved.Revision != "v1" {
		t.Fatal(string(data), err)
	}
	for _, fields := range []Fields{nil, {"title": "a"}, {"title": "a", "other": "b"}} {
		if _, err := state.Acknowledge("v1", fields, "v2"); err == nil {
			t.Fatal("accepted mismatched acknowledgement", fields)
		}
		conflict := state
		conflict.Conflicts = []string{"title"}
		if _, _, err := conflict.Resolve(fields, "v1", []string{"title"}); err == nil {
			t.Fatal("resolved mismatched snapshot", fields)
		}
	}
}
