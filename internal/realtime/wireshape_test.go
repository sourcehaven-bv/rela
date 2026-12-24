package realtime

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// fullMessage is a message view with every key set, in wire order. No real
// message sets them all: action and outputs exclude each other.
const fullMessage = `{"seq":2,"rev":3,"type":"text","author":{"user":"alice"},"at":"2026-01-02T03:04:05Z",` +
	`"props":{"body":"x"},"reply_to":1,"reply_count":4,"last_reply_at":"2026-01-03T03:04:05Z","inline":true,` +
	`"batch":2,"edited_at":"2026-01-04T03:04:05Z","mentions":[{"text":"@bob","kind":"user"}],` +
	`"files":[{"id":"f1","property":"doc","name":"a.txt","mime":"text/plain","size":5}],` +
	`"removed":{"at":"2026-01-05T03:04:05Z","kind":"own"},` +
	`"action":{"name":"accept","status":"done","at":"2026-01-06T03:04:05Z"},` +
	`"outputs":{"status":"done","writer":{"user":"alice"}},"triggered_by":"trigger:t",` +
	`"_actions":["edit"],"edit_until":"2026-01-07T03:04:05Z","release_after":"2026-01-08T03:04:05Z"}`

// TestMessageView_WireShape pins the keys of a message view and their
// order: the embedded thread stays flat on the wire.
func TestMessageView_WireShape(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{"full": fullMessage, "empty": `{"seq":0,"rev":0}`} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var m MessageView
			require.NoError(t, json.Unmarshal([]byte(want), &m))
			got, err := json.Marshal(m)
			require.NoError(t, err)
			require.Equal(t, want, string(got))
		})
	}
}
