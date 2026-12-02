//go:build postgres && !memorybackend && !sqlite

package relaserver

import (
	"strings"
	"testing"
)

func TestConfigEditing_RefusedOnPostgres(t *testing.T) {
	if !strings.Contains(configEditingRefusal, "several nodes") {
		t.Fatalf("configEditingRefusal = %q, want the multi-node reason", configEditingRefusal)
	}
}
