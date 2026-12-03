package main

import "testing"

func TestNotificationTarget(t *testing.T) {
	p, path, ok := notificationTarget(map[string]any{"project": "p1", "type": "taak", "id": "A B"})
	if !ok || p != "p1" || path != "/entity/taak/A%20B" {
		t.Fatalf("notificationTarget = %q, %q, %v", p, path, ok)
	}
	if _, _, ok := notificationTarget(map[string]any{"project": "p1"}); ok {
		t.Fatal("incomplete data must not resolve")
	}
}
