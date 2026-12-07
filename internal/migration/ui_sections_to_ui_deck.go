package migration

import (
	"errors"

	"gopkg.in/yaml.v3"
)

func init() {
	Register(&UISectionsToUIDeckMigration{})
}

// UISectionsToUIDeckMigration moves the two data-entry.yaml blocks only the
// Deck UI reads, `quick_entry:` and `app.about:`, to `ui.deck.quick_entry`
// and `ui.deck.about` (TKT-HTMV6G1). It moves each key on its own and keeps
// its comments. A key whose new place is set, or whose path to it is not a
// mapping, is a conflict: it stays where it is and validation refuses it.
// A null source is removed, and an `app:` left empty is removed.
type UISectionsToUIDeckMigration struct{}

// Name implements [Migration].
func (m *UISectionsToUIDeckMigration) Name() string { return "ui-sections-to-ui-deck" }

// Description implements [Migration].
func (m *UISectionsToUIDeckMigration) Description() string {
	return "Move quick_entry and app.about to ui.deck.quick_entry and ui.deck.about"
}

// FileTypes implements [Migration].
func (m *UISectionsToUIDeckMigration) FileTypes() []FileType {
	return []FileType{FileTypeDataEntry}
}

// Detect reports whether Apply would move or remove a key. Conflicting
// keys alone do not count, so the migration settles.
func (m *UISectionsToUIDeckMigration) Detect(doc *yaml.Node) bool {
	root := GetDocumentRoot(doc)
	if root == nil || root.Kind != yaml.MappingNode {
		return false
	}
	return len(movableUIKeys(root)) > 0
}

// Apply moves every key [UISectionsToUIDeckMigration.Detect] counts.
func (m *UISectionsToUIDeckMigration) Apply(doc *yaml.Node) error {
	root := GetDocumentRoot(doc)
	if root == nil || root.Kind != yaml.MappingNode {
		return errors.New("empty document")
	}
	for _, k := range movableUIKeys(root) {
		parent := k.parent(root)
		if isNullNode(k.value(root)) {
			DeleteMapKey(parent, k.key)
			continue
		}
		deck := EnsureMapping(EnsureMapping(root, "quick_entry", "ui"), "", "deck")
		deck.Content = append(deck.Content, GetMapKey(parent, k.key), k.value(root))
		DeleteMapKey(parent, k.key)
	}
	if app := GetMapValue(root, "app"); app != nil && app.Kind == yaml.MappingNode && len(app.Content) == 0 {
		DeleteMapKey(root, "app")
	}
	return nil
}

// uiKeyMove is one key this migration moves: key, found in the mapping at
// the top level (inApp false) or under `app:`.
type uiKeyMove struct {
	key   string
	inApp bool
}

var uiKeyMoves = []uiKeyMove{{key: "quick_entry"}, {key: "about", inApp: true}}

// parent is the mapping that holds the key, or nil.
func (k uiKeyMove) parent(root *yaml.Node) *yaml.Node {
	if !k.inApp {
		return root
	}
	return GetMapValue(root, "app")
}

// value is the key's value, or nil when it is absent.
func (k uiKeyMove) value(root *yaml.Node) *yaml.Node {
	return GetMapValue(k.parent(root), k.key)
}

// movableUIKeys lists the keys Apply may move or remove now.
func movableUIKeys(root *yaml.Node) []uiKeyMove {
	var out []uiKeyMove
	for _, k := range uiKeyMoves {
		v := k.value(root)
		switch {
		case v == nil:
		case isNullNode(v):
			out = append(out, k)
		case uiDeckAccepts(root, k.key):
			out = append(out, k)
		}
	}
	return out
}

// uiDeckAccepts reports whether `ui.deck.<key>` can be created: every
// level is absent, null or a mapping, and the key itself is not set.
func uiDeckAccepts(root *yaml.Node, key string) bool {
	ui := GetMapValue(root, "ui")
	if ui == nil || isNullNode(ui) {
		return true
	}
	if ui.Kind != yaml.MappingNode {
		return false
	}
	deck := GetMapValue(ui, "deck")
	if deck == nil || isNullNode(deck) {
		return true
	}
	return deck.Kind == yaml.MappingNode && GetMapKey(deck, key) == nil
}

// isNullNode reports whether n is an explicit or empty YAML null.
func isNullNode(n *yaml.Node) bool {
	return n != nil && n.Kind == yaml.ScalarNode && n.ShortTag() == "!!null"
}
