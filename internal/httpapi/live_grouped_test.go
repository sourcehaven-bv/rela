package httpapi

import (
	"encoding/json"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// groupedHead is the part of a grouped list head the tests read.
type groupedHead struct {
	Meta struct {
		Total  int `json:"total"`
		Groups []struct {
			Key   map[string]*string `json:"key"`
			Total int                `json:"total"`
			IDs   []string           `json:"ids"`
		} `json:"groups"`
	} `json:"meta"`
}

func (f deltaFrame) groups(t *testing.T) map[string]int {
	t.Helper()
	var h groupedHead
	if err := json.Unmarshal(f.Head, &h); err != nil {
		t.Fatalf("head %s: %v", f.Head, err)
	}
	out := map[string]int{}
	for _, g := range h.Meta.Groups {
		k := "<none>"
		if v := g.Key["status"]; v != nil {
			k = *v
		}
		out[k] = g.Total
	}
	return out
}

func statusTicket(id, title, status string) *entity.Entity {
	e := ticket(id, title)
	e.Properties["status"] = status
	return e
}

// A row moving between groups sends the row, the order and a head whose
// totals moved. Writes to hidden rows send nothing, so no total counts them.
func TestLiveDelta_GroupedMoves(t *testing.T) {
	env := newLiveEnv(t, aclProjectRowsGrant(t, nil))
	update(t, env.app, statusTicket("TKT-VIS", "visible", "open"))
	c, conn := env.open(t, "alice")
	env.subscribeDelta(t, "alice", conn, "board", "/api/v1/tickets?group_by=status")

	first := nextDelta(t, c)
	if !first.Reset || len(first.Rows) != 1 {
		t.Fatalf("reset = %+v, want TKT-VIS", first)
	}
	if got := first.groups(t); len(got) != 1 || got["open"] != 1 {
		t.Fatalf("groups = %v, want open:1", got)
	}

	update(t, env.app, statusTicket("TKT-HID", "hidden", "open"))
	write(t, env.app, statusTicket("TKT-NEW", "new", "open"))
	seedRelation(env.app, entity.NewRelation("TKT-NEW", "belongs-to", "PRJ-9"))
	deltaQuiet(t, c)

	update(t, env.app, statusTicket("TKT-VIS", "visible", "done"))
	d := nextDelta(t, c)
	if got := d.titles(t); len(got) != 1 || got["TKT-VIS"] != "visible" {
		t.Fatalf("rows = %v, want TKT-VIS", got)
	}
	if got := d.groups(t); len(got) != 1 || got["done"] != 1 {
		t.Fatalf("groups = %v, want done:1", got)
	}
	var h groupedHead
	if err := json.Unmarshal(d.Head, &h); err != nil {
		t.Fatal(err)
	}
	if ids := h.Meta.Groups[0].IDs; len(ids) != 1 || ids[0] != "TKT-VIS" {
		t.Fatalf("done ids = %v, want TKT-VIS", ids)
	}
}

// per_group=0 serves counts only: frames carry the head and no rows.
func TestLiveDelta_GroupedCountsOnly(t *testing.T) {
	env := newLiveEnv(t, func(app *App) {
		seedEntity(app, statusTicket("TKT-1", "one", "open"))
	})
	c, conn := env.open(t, "bob")
	env.subscribeDelta(t, "bob", conn, "counts", "/api/v1/tickets?group_by=status&per_group=0")

	first := nextDelta(t, c)
	if !first.Reset || len(first.Rows) != 0 || first.groups(t)["open"] != 1 {
		t.Fatalf("reset = %+v, want open:1 without rows", first)
	}

	write(t, env.app, statusTicket("TKT-2", "two", "open"), statusTicket("TKT-3", "three", "done"))
	d := nextDelta(t, c)
	for d.Head == nil {
		if d.Rows != nil || d.Order != nil {
			t.Fatalf("frame = %+v, want no rows", d)
		}
		d = nextDelta(t, c)
	}
	got := d.groups(t)
	if d.Rows != nil || got["open"] != 2 || got["done"] != 1 {
		t.Fatalf("frame = %+v groups %v, want open:2 done:1 without rows", d, got)
	}
}
