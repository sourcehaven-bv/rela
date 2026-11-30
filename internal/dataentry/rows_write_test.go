package dataentry

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

func newRowsTestApp(t *testing.T) *App {
	t.Helper()
	meta, err := metamodel.Parse([]byte(`version: "1.0"
entities:
  order:
    label: Order
    id_prefix: "ORD-"
    properties:
      title: {type: string}
      lines:
        type: rows
        rows:
          max: 2
          fields:
            item: {type: string, required: true}
            qty: {type: integer}
`))
	if err != nil {
		t.Fatal(err)
	}
	cfg := &dataentryconfig.Config{Forms: map[string]dataentryconfig.Form{}, Lists: map[string]dataentryconfig.List{}}
	app := newAppFromParts(cfg, meta, newFixture())
	app.broker = newEventBroker()
	bindRepo(app, t.TempDir())
	seedEntity(app, &entity.Entity{ID: "ORD-1", Type: "order", Properties: map[string]any{"title": "T"}})
	return app
}

func patchRows(t *testing.T, app *App, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/orders/ORD-1", strings.NewReader(body))
	rec := httptest.NewRecorder()
	app.write.handleV1UpdateEntity(rec, req, "order", "orders", "ORD-1")
	return rec
}

func TestRowsWritable(t *testing.T) {
	app := newRowsTestApp(t)
	v := withSchemaReadOnly(app.Meta(), &entity.Entity{Type: "order"}, FieldVerdicts{})
	if w, ok := v.Writable["lines"]; ok && !w {
		t.Fatal("rows property marked read-only")
	}
}

func TestRowsPatchPointers(t *testing.T) {
	tests := []struct {
		name     string
		body     string
		wantCode int
		wantPtr  string
	}{
		{"valid", `{"properties":{"lines":[{"item":"a","qty":2}]}}`, http.StatusOK, ""},
		{"over max", `{"properties":{"lines":[{"item":"a"},{"item":"b"},{"item":"c"}]}}`,
			http.StatusUnprocessableEntity, "/properties/lines"},
		{"unknown field", `{"properties":{"lines":[{"item":"a"},{"shade":"x"}]}}`,
			http.StatusUnprocessableEntity, "/properties/lines/1"},
		{"soft cell", `{"properties":{"lines":[{"item":"a"},{"qty":1}]}}`, http.StatusOK, "/properties/lines/1/item"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := patchRows(t, newRowsTestApp(t), tc.body)
			if rec.Code != tc.wantCode {
				t.Fatalf("code = %d, want %d: %s", rec.Code, tc.wantCode, rec.Body.String())
			}
			var body struct {
				Errors   []struct{ Source struct{ Pointer string } } `json:"errors"`
				Warnings []struct{ Path string }                     `json:"warnings"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, e := range body.Errors {
				got = append(got, e.Source.Pointer)
			}
			for _, w := range body.Warnings {
				got = append(got, w.Path)
			}
			if tc.wantPtr == "" {
				if len(got) != 0 {
					t.Fatalf("pointers = %v, want none", got)
				}
				return
			}
			if len(got) != 1 || got[0] != tc.wantPtr {
				t.Fatalf("pointers = %v, want [%s]", got, tc.wantPtr)
			}
		})
	}
}

func TestRowsPatchOps(t *testing.T) {
	app := newRowsTestApp(t)
	if rec := patchRows(t, app, `{"rows":{"lines":[{"op":"insert","key":"a","values":{"item":"x"}}]}}`); rec.Code != http.StatusOK {
		t.Fatalf("insert: %d %s", rec.Code, rec.Body.String())
	}
	rec := patchRows(t, app, `{"rows":{"lines":[{"op":"update","key":"a","values":{"qty":3}}]}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("update: %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Properties struct {
			Lines []map[string]any `json:"lines"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Properties.Lines) != 1 || body.Properties.Lines[0]["key"] != "a" ||
		body.Properties.Lines[0]["qty"] != float64(3) || body.Properties.Lines[0]["item"] != "x" {

		t.Fatalf("lines = %v", body.Properties.Lines)
	}
	rec = patchRows(t, app, `{"rows":{"lines":[{"op":"remove","key":"nope"}]}}`)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "invalid_row_op") {
		t.Fatalf("missing key: %d %s", rec.Code, rec.Body.String())
	}
}

func TestRowsPatchOpsIfMatchStale(t *testing.T) {
	app := newRowsTestApp(t)
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/orders/ORD-1",
		strings.NewReader(`{"rows":{"lines":[{"op":"insert","values":{"item":"x"}}]}}`))
	req.Header.Set("If-Match", `"stale"`)
	rec := httptest.NewRecorder()
	app.write.handleV1UpdateEntity(rec, req, "order", "orders", "ORD-1")
	if rec.Code != http.StatusPreconditionFailed {
		t.Fatalf("stale If-Match on a rows-only patch: %d %s", rec.Code, rec.Body.String())
	}
}
