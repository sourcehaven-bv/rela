package flowview

import (
	"encoding/json"
	"reflect"
	"testing"
)

// fullRun is a run with every key set, in wire order.
const fullRun = `{"id":"RUN-1","title":"T","flow":"onboarding","flow_label":"Onboarding","version":"v1",` +
	`"subject":"PER-1","subject_title":"Ada","state":"collect","state_label":"Collect","status":"working",` +
	`"generation":3,"started":"2026-01-02T03:04:05Z","completed":"2026-01-03T03:04:05Z",` +
	`"entered_at":"2026-01-04T03:04:05Z","active":true,"waiting":{"you_hold":true},` +
	`"log":[{"at":"2026-01-02T03:04:05Z","state":"collect","label":"Collect","via":"start"}],"diagram":"D",` +
	`"parallel":[{"branch":"it","state":"it","state_label":"IT","status":"working","generation":2,` +
	`"entered_at":"2026-01-05T03:04:05Z","arrived":true,"waiting":{"you_hold":false},"complete":true}],` +
	`"failed_message":"F","_actions":{"complete":true,"manage":true,"cancel":true,"retry":true}}`

// emptyRun is the zero run: the keys that are always present.
const emptyRun = `{"id":"","flow":"","flow_label":"","version":"","state":"","state_label":"","status":"",` +
	`"generation":0,"active":false,"_actions":{"complete":false,"manage":false,"cancel":false,"retry":false}}`

// TestRun_WireShape pins the keys of a run and their order: the embedded
// groups stay flat on the wire.
func TestRun_WireShape(t *testing.T) {
	for name, want := range map[string]string{"full": fullRun, "empty": emptyRun} {
		t.Run(name, func(t *testing.T) {
			var r Run
			if err := json.Unmarshal([]byte(want), &r); err != nil {
				t.Fatal(err)
			}
			v := reflect.ValueOf(r)
			for _, f := range reflect.VisibleFields(v.Type()) {
				if name == "full" && v.FieldByIndex(f.Index).IsZero() {
					t.Errorf("fullRun does not set %s; add its key", f.Name)
				}
			}
			got, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != want {
				t.Errorf("wire shape changed\n got %s\nwant %s", got, want)
			}
		})
	}
}
