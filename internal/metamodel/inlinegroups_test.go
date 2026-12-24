package metamodel

import (
	"bytes"
	"testing"

	"gopkg.in/yaml.v3"
)

const inlineGroupsSchema = `version: "1"
entities:
  base:
    label: Base
    label_plural: Bases
    description: About base.
    notice: Base notice.
    plural: bases
    id_prefix: BA-
    properties:
      doc:
        type: file
        required: true
        accept:
          - image/png
        scan_cmd:
          - clam
        transform:
          - cmd:
              - strip
        display:
          image: true
      ext:
        type: external_ref
        system: jira
        sync: true
      name:
        type: string
    default_sort:
      - property: name
    color: red
    border_color: blue
    display_property: name
    query_scopes:
      mine: "true"
    abstract: true
  child:
    label: Child
    notice: Child notice.
    id_prefix: CH-
    properties:
      doc:
        type: file
        scan: "off"
      extra:
        type: file
        accept:
          - application/pdf
        scan: "off"
        scan_cmd:
          - clam
    border_color: green
    extends: base
`

type inlineGroupsFile struct {
	Version  string               `yaml:"version"`
	Entities map[string]EntityDef `yaml:"entities"`
}

func decodeStrict(t *testing.T, src string) (inlineGroupsFile, error) {
	t.Helper()
	var f inlineGroupsFile
	dec := yaml.NewDecoder(bytes.NewReader([]byte(src)))
	dec.KnownFields(true)
	err := dec.Decode(&f)
	return f, err
}

// TestInlineGroups_KeysStayFlat pins the file format: the embedded groups of
// EntityDef and PropertyDef add no level, and their keys keep their place.
func TestInlineGroups_KeysStayFlat(t *testing.T) {
	f, err := decodeStrict(t, inlineGroupsSchema)
	assertNoError(t, err)

	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	assertNoError(t, enc.Encode(f))
	assertEqual(t, out.String(), inlineGroupsSchema)
}

func TestInlineGroups_GroupNameIsNoKey(t *testing.T) {
	for _, key := range []string{"typedocs", "typecolors", "typeinheritance"} {
		_, err := decodeStrict(t, "entities: {a: {label: A, "+key+": {}}}")
		assertError(t, err)
	}
	for _, key := range []string{"fileoptions", "externalrefoptions"} {
		_, err := decodeStrict(t, "entities: {a: {label: A, properties: {p: {type: file, "+key+": {}}}}}")
		assertError(t, err)
	}
}

// TestInlineGroups_VariantOverlaysPerKey: a variant that sets one key of a
// group keeps the parent's other keys of that group.
func TestInlineGroups_VariantOverlaysPerKey(t *testing.T) {
	m, err := Parse([]byte(inlineGroupsSchema))
	assertNoError(t, err)
	child := m.Entities["child"]
	assertEqual(t, child.TypeDocs, TypeDocs{Description: "About base.", Notice: "Child notice."})
	assertEqual(t, child.TypeColors, TypeColors{Color: "red", BorderColor: "green"})
	assertEqual(t, child.Abstract.Set, false)
	assertEqual(t, child.Extends, "base")

	doc := child.Properties["doc"]
	assertEqual(t, doc.Scan, ScanOff)
	assertEqual(t, len(doc.Accept), 1)
	assertEqual(t, len(doc.ScanCmd), 1)
	assertEqual(t, len(doc.Transform), 1)
	assertEqual(t, child.Properties["ext"].ExternalRefOptions, ExternalRefOptions{System: "jira", Sync: true})
}
