package configtree

import (
	"bytes"
	"encoding/json"
	"testing"

	"gopkg.in/yaml.v3"
)

func readTree(t *testing.T, src []byte) any {
	t.Helper()
	var doc yaml.Node
	if err := yaml.Unmarshal(src, &doc); err != nil {
		t.Fatal(err)
	}
	tree, err := FromYAML(&doc)
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

// wire sends a tree through its JSON form and back, as the browser would.
func wire(t *testing.T, tree any) any {
	t.Helper()
	raw, err := json.Marshal(tree)
	if err != nil {
		t.Fatal(err)
	}
	back, err := DecodeJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	return back
}
