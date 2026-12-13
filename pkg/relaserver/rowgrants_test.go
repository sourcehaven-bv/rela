//go:build !postgres && !memorybackend && !sqlite

package relaserver

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// The end-to-end scenario of row access by property value (TKT-3X3P163): an
// initiative is private, for its team, or for everyone. The server runs from
// project files, so the policy load, the read gate, the write gate and the
// affordances are the production wiring.

const privacySchema = `version: "1.0"
types:
  privacy: {values: [private, team, everyone]}
  phase: {values: [draft, final]}
entities:
  person:
    label: Person
    plural: people
    id_prefix: PER
    id_type: manual
    display_property: title
    properties:
      title: {type: string}
  program:
    label: Program
    id_prefix: PRG
    id_type: manual
    display_property: title
    properties:
      title: {type: string}
      initiatives: {type: integer, rollup: {via: contains, count: true}}
      due: {type: date, rollup: {via: contains, max: until}}
  initiative:
    label: Initiative
    id_prefix: INI
    id_type: manual
    properties:
      title: {type: string, required: true}
      privacy: {type: privacy}
      phase: {type: phase}
      from: {type: date}
      until: {type: date}
relations:
  owns: {label: owns, from: [person], to: [initiative]}
  contains: {label: contains, from: [program], to: [initiative]}
  supports: {label: supports, from: [initiative], to: [initiative]}
`

const privacyDataEntry = `app: {name: Initiatives}
lists:
  initiatives:
    entity_type: initiative
    title: Initiatives
    columns: [{property: title}]
gantts:
  plan:
    hierarchy: [contains]
    sources:
      program: {label: title}
      initiative: {start: from, end: until}
`

const privacyACL = `roles:
  everyone:
    read:
      - program
      - person
      - {type: initiative, when: "entity.privacy == 'everyone'"}
  team:
    read:
      - {type: initiative, when: "entity.privacy == 'team'"}
    update:
      - {type: initiative, when: "entity.phase == 'draft'"}
    delete: [initiative]
    fields:
      initiative:
        - field: title
        - field: phase
  owner:
    read: [initiative]
    update: [initiative]
assignments:
  tim: team
role_relations:
  owns: {confers: owner}
`

func privacyServer(t *testing.T) *server {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"schema.yaml": privacySchema, "data-entry.yaml": privacyDataEntry, "acl.yaml": privacyACL,
		"entities/people/olga.md":          "---\nid: olga\ntype: person\ntitle: Olga\n---\n",
		"entities/people/tim.md":           "---\nid: tim\ntype: person\ntitle: Tim\n---\n",
		"entities/people/eve.md":           "---\nid: eve\ntype: person\ntitle: Eve\n---\n",
		"entities/programs/PRG-1.md":       "---\nid: PRG-1\ntype: program\ntitle: Program\n---\n",
		"relations/olga--owns--INI-own.md": "---\nfrom: olga\nrelation: owns\nto: INI-own\n---\n",
	}
	for id, row := range map[string]struct{ privacy, phase, until string }{
		"INI-own":   {"private", "draft", "2027-12-31"},
		"INI-draft": {"team", "draft", "2027-03-01"},
		"INI-final": {"team", "final", "2027-04-01"},
		"INI-all":   {"everyone", "draft", "2027-02-01"},
		"INI-unset": {"", "draft", "2028-12-31"},
	} {
		privacy := ""
		if row.privacy != "" {
			privacy = "privacy: " + row.privacy + "\n"
		}
		files["entities/initiatives/"+id+".md"] = fmt.Sprintf(
			"---\nid: %s\ntype: initiative\ntitle: Secretplan %s\n%sphase: %s\nfrom: \"2027-01-01\"\nuntil: %q\n---\n",
			id, id, privacy, row.phase, row.until)
		files["relations/PRG-1--contains--"+id+".md"] = fmt.Sprintf(
			"---\nfrom: PRG-1\nrelation: contains\nto: %s\n---\n", id)
	}
	for name, body := range files {
		p := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(body), 0o644))
	}
	return startConfigServer(t, dir)
}

func getJSON(t *testing.T, srv *server, user, path string, into any) string {
	t.Helper()
	rec := call(t, srv, user, http.MethodGet, path, nil)
	require.Equal(t, http.StatusOK, rec.Code, "%s as %s: %s", path, user, rec.Body.String())
	if into != nil {
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), into))
	}
	return rec.Body.String()
}

var privacyReads = map[string][]string{
	"eve":  {"INI-all"},
	"tim":  {"INI-all", "INI-draft", "INI-final"},
	"olga": {"INI-all", "INI-own"},
}

func TestRowGrants_HTTPReads(t *testing.T) {
	t.Parallel()
	srv := privacyServer(t)
	all := []string{"INI-all", "INI-draft", "INI-final", "INI-own", "INI-unset"}
	lastUntil := map[string]string{"eve": "2027-02-01", "tim": "2027-04-01", "olga": "2027-12-31"}

	for user, want := range privacyReads {
		hidden := slices.DeleteFunc(slices.Clone(all), func(id string) bool { return slices.Contains(want, id) })
		noLeak := func(surface, body string) {
			t.Helper()
			for _, id := range hidden {
				require.NotContains(t, body, id, "%s names %s to %s", surface, id, user)
			}
		}
		ids := func(l v1.ListResponse) []string {
			var out []string
			for _, e := range l.Data {
				out = append(out, e.ID)
			}
			slices.Sort(out)
			return out
		}

		var list v1.ListResponse
		noLeak("list", getJSON(t, srv, user, "/api/v1/initiatives", &list))
		require.Equal(t, want, ids(list))
		require.Equal(t, len(want), list.Meta.Total, "the total counts readable rows only")

		var found v1.ListResponse
		noLeak("search", getJSON(t, srv, user, "/api/v1/_search?q=Secretplan", &found))
		require.Equal(t, want, ids(found))

		var program v1.Entity
		noLeak("include", getJSON(t, srv, user, "/api/v1/programs/PRG-1?include=contains", &program))
		require.EqualValues(t, len(want), program.Properties["initiatives"], "roll-up count for %s", user)
		require.Equal(t, lastUntil[user], program.Properties["due"], "roll-up value for %s", user)

		gantt := getJSON(t, srv, user, "/api/v1/_gantts/plan", nil)
		noLeak("gantt", gantt)
		require.Contains(t, gantt, lastUntil[user], "the gantt span ends with the last readable row")

		for _, id := range want {
			getJSON(t, srv, user, "/api/v1/initiatives/"+id, nil)
		}
		absent := call(t, srv, user, http.MethodGet, "/api/v1/initiatives/INI-nope", nil)
		for _, id := range hidden {
			rec := call(t, srv, user, http.MethodGet, "/api/v1/initiatives/"+id, nil)
			require.Equal(t, http.StatusNotFound, rec.Code)
			require.Equal(t, strings.ReplaceAll(absent.Body.String(), "INI-nope", id), rec.Body.String())
		}
	}
}

func TestRowGrants_HTTPWrites(t *testing.T) {
	t.Parallel()
	srv := privacyServer(t)
	patch := func(user, id string, props map[string]any) int {
		t.Helper()
		return call(t, srv, user, http.MethodPatch, "/api/v1/initiatives/"+id, map[string]any{"properties": props}).Code
	}
	title := map[string]any{"title": "Changed"}

	require.Equal(t, http.StatusOK, patch("tim", "INI-draft", title))
	require.Equal(t, http.StatusForbidden, patch("tim", "INI-final", title), "readable, but not in draft")
	require.Equal(t, http.StatusForbidden, patch("tim", "INI-all", title), "read through everyone, which updates nothing")
	require.Equal(t, http.StatusNotFound, patch("tim", "INI-own", title))
	require.Equal(t, http.StatusNotFound, patch("tim", "INI-unset", title))
	require.Equal(t, http.StatusForbidden, patch("tim", "INI-draft", map[string]any{"privacy": "everyone"}),
		"`fields:` leaves privacy out")
	require.Equal(t, http.StatusOK, patch("olga", "INI-own", title))

	link := func(user, from, to string) int {
		t.Helper()
		return call(t, srv, user, http.MethodPatch, "/api/v1/initiatives/"+from, map[string]any{
			"relations": map[string]any{"supports": map[string]any{
				"data": []map[string]any{{"type": "initiative", "id": to}},
			}},
		}).Code
	}
	require.Equal(t, http.StatusForbidden, link("tim", "INI-final", "INI-all"))
	require.NotEqual(t, http.StatusOK, link("tim", "INI-draft", "INI-own"), "a hidden target")

	var e v1.Entity
	getJSON(t, srv, "tim", "/api/v1/initiatives/INI-draft", &e)
	require.True(t, e.Actions["update"])
	getJSON(t, srv, "tim", "/api/v1/initiatives/INI-final", &e)
	require.False(t, e.Actions["update"], "the UI does not offer an update the gate refuses")
	require.True(t, e.Actions["delete"])

	require.Equal(t, http.StatusOK, patch("tim", "INI-draft", map[string]any{"phase": "final"}),
		"the condition is judged on the stored row")
	require.Equal(t, http.StatusForbidden, patch("tim", "INI-draft", title))

	require.Equal(t, http.StatusNotFound, call(t, srv, "tim", http.MethodDelete, "/api/v1/initiatives/INI-own", nil).Code)
	require.Equal(t, http.StatusForbidden, call(t, srv, "eve", http.MethodDelete, "/api/v1/initiatives/INI-all", nil).Code)
}
