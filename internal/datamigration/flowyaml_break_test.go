package datamigration

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestFlowYAML_EscapesYAMLLineBreaks(t *testing.T) {
	for _, tc := range []struct{ name, sep string }{
		{"NEL", "\u0085"}, {"LS", " "}, {"PS", " "}, {"LF", "\n"}, {"CR", "\r"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			def := "x" + tc.sep + "- drop_entities: {type: task}"
			line := "  # - set_default: {entity: task, property: p, value: " + flowYAML(def) + "}\n"
			if strings.ContainsAny(line[:len(line)-1], "\n\r\u0085  ") {
				t.Fatalf("raw line break in %q", line)
			}
			doc := map[string]any{}
			if err := yaml.Unmarshal([]byte("steps:\n"+line), &doc); err != nil || doc["steps"] != nil {
				t.Fatalf("comment produced steps %v, err %v", doc["steps"], err)
			}
			var v string
			if err := yaml.Unmarshal([]byte(flowYAML(def)), &v); err != nil || v != def {
				t.Fatalf("round trip: %q, %v", v, err)
			}
		})
	}
}
