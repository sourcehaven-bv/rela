package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	entityPkg "github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/ingest"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// newHookTestApp builds an App whose config carries the given hooks. The
// metamodel is newTestAppV1's (ticket/feature), so hooks below act on `ticket`.
func newHookTestApp(t *testing.T, hooks map[string]dataentryconfig.Webhook) *App {
	t.Helper()
	app := newActionTestApp(t, map[string]string{})
	app.Cfg().Webhooks = hooks
	return app
}

// postHook drives a delivery through the REAL production router, so route
// registration and reachability are exercised, not just the handler.
func postHook(t *testing.T, app *App, hookID, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/hooks/"+hookID, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Host = "127.0.0.1:8080"
	rec := httptest.NewRecorder()
	app.NewRouter().ServeHTTP(rec, req)
	return rec
}

// listTickets returns every stored ticket, for assertions about how many
// entities a sequence of deliveries produced.
func listTickets(t *testing.T, app *App) []*entityPkg.Entity {
	t.Helper()
	var out []*entityPkg.Entity
	for e, err := range app.store.ListEntities(context.Background(), store.EntityQuery{Type: "ticket", Faces: store.InWorld(store.TrivialScope())}) {
		if err != nil {
			t.Fatalf("list tickets: %v", err)
		}
		out = append(out, e)
	}
	return out
}

// decodeHookResult decodes the JSON body of a successful delivery.
func decodeHookResult(t *testing.T, rec *httptest.ResponseRecorder) webhookResult {
	t.Helper()
	var res webhookResult
	if err := json.NewDecoder(rec.Body).Decode(&res); err != nil {
		t.Fatalf("decode result: %v (body %q)", err, rec.Body.String())
	}
	return res
}

// TestWebhookRoutes_ThreeWorkflows drives each of the ticket's three shapes end
// to end through the production router.
func TestWebhookRoutes_ThreeWorkflows(t *testing.T) {
	t.Run("always create", func(t *testing.T) {
		app := newHookTestApp(t, map[string]dataentryconfig.Webhook{
			"intake": {
				CreateIfMissing: &dataentryconfig.WebhookCreate{
					Type:       "ticket",
					Properties: map[string]string{"title": "{{body.subject}}", "status": "open"},
				},
			},
		})

		// Two deliveries with identical payloads must produce TWO entities:
		// always-create has no match key and must not dedup.
		for i := range 2 {
			rec := postHook(t, app, "intake", `{"subject":"Printer on fire"}`)
			if rec.Code != http.StatusOK {
				t.Fatalf("delivery %d: status %d (%s)", i, rec.Code, rec.Body.String())
			}
			if got := decodeHookResult(t, rec).Action; got != "created" {
				t.Errorf("delivery %d: action = %q, want created", i, got)
			}
		}

		tickets := listTickets(t, app)
		if len(tickets) != 2 {
			t.Fatalf("always-create produced %d entities, want 2", len(tickets))
		}
		if got := tickets[0].Properties["title"]; got != "Printer on fire" {
			t.Errorf("title = %v, want interpolated body value", got)
		}
	})

	t.Run("find or create", func(t *testing.T) {
		app := newHookTestApp(t, map[string]dataentryconfig.Webhook{
			"alert": {
				Find: &dataentryconfig.WebhookFind{Type: "ticket", Match: []string{"title"}},
				CreateIfMissing: &dataentryconfig.WebhookCreate{
					Properties: map[string]string{"title": "{{body.title}}", "status": "open"},
				},
				Then: []dataentryconfig.WebhookStep{{
					AppendSection: &dataentryconfig.WebhookAppendSection{
						Section: "Notifications",
						Content: "- {{body.state}}",
					},
				}},
			},
		})

		first := postHook(t, app, "alert", `{"title":"web01/http","state":"CRITICAL"}`)
		if first.Code != http.StatusOK {
			t.Fatalf("first delivery: status %d (%s)", first.Code, first.Body.String())
		}
		if got := decodeHookResult(t, first).Action; got != "created" {
			t.Fatalf("first delivery action = %q, want created", got)
		}

		second := postHook(t, app, "alert", `{"title":"web01/http","state":"WARNING"}`)
		if second.Code != http.StatusOK {
			t.Fatalf("second delivery: status %d (%s)", second.Code, second.Body.String())
		}
		if got := decodeHookResult(t, second).Action; got != "updated" {
			t.Fatalf("second delivery action = %q, want updated (it must find the first)", got)
		}

		tickets := listTickets(t, app)
		if len(tickets) != 1 {
			t.Fatalf("find-or-create produced %d entities, want 1", len(tickets))
		}
		// Both notifications must have accumulated in the one entity.
		body := tickets[0].Content
		for _, want := range []string{"CRITICAL", "WARNING", "## Notifications"} {
			if !strings.Contains(body, want) {
				t.Errorf("body missing %q; got %q", want, body)
			}
		}
	})

	t.Run("find and update only", func(t *testing.T) {
		app := newHookTestApp(t, map[string]dataentryconfig.Webhook{
			"resolve": {
				Find: &dataentryconfig.WebhookFind{Type: "ticket", Match: []string{"title"}},
				Then: []dataentryconfig.WebhookStep{{
					Set: map[string]string{"status": "{{body.status}}"},
				}},
			},
		})

		// No match yet: a no-op, and explicitly NOT a create.
		miss := postHook(t, app, "resolve", `{"title":"absent","status":"closed"}`)
		if miss.Code != http.StatusOK {
			t.Fatalf("miss: status %d (%s)", miss.Code, miss.Body.String())
		}
		if got := decodeHookResult(t, miss).Action; got != "no_match" {
			t.Errorf("miss action = %q, want no_match", got)
		}
		if n := len(listTickets(t, app)); n != 0 {
			t.Fatalf("find-and-update-only created %d entities, want 0", n)
		}

		// Seed an entity, then the same delivery must update it.
		created, err := app.write.manager.CreateEntity(context.Background(),
			&entityPkg.Entity{Type: "ticket", Properties: map[string]any{
				"title": "seeded", "status": "open",
			}}, entityPkg.CreateOptions{})
		if err != nil {
			t.Fatalf("seed: %v", err)
		}

		hit := postHook(t, app, "resolve", `{"title":"seeded","status":"closed"}`)
		if hit.Code != http.StatusOK {
			t.Fatalf("hit: status %d (%s)", hit.Code, hit.Body.String())
		}
		if got := decodeHookResult(t, hit).Action; got != "updated" {
			t.Errorf("hit action = %q, want updated", got)
		}

		got, err := app.store.GetEntity(context.Background(), created.Entity.Ref())
		if err != nil {
			t.Fatalf("reload: %v", err)
		}
		if got.Properties["status"] != "closed" {
			t.Errorf("status = %v, want closed", got.Properties["status"])
		}
	})
}

// TestWebhookRoutes_ReachableThroughRouter is the BUG-F3ADZO guard, with the
// same oracle as TestWebhook_ReachableThroughRouter: /hooks/ is not an /api/
// path, so an unregistered route falls through to the SPA catch-all and answers
// 200 HTML — which would read as success to a naive status check.
func TestWebhookRoutes_ReachableThroughRouter(t *testing.T) {
	app := newHookTestApp(t, map[string]dataentryconfig.Webhook{
		"intake": {
			CreateIfMissing: &dataentryconfig.WebhookCreate{
				Type:       "ticket",
				Properties: map[string]string{"title": "{{body.subject}}"},
			},
		},
	})

	rec := postHook(t, app, "intake", `{"subject":"routed"}`)

	if body := rec.Body.String(); strings.Contains(body, "<!") || strings.Contains(body, "<html") {
		t.Fatalf("POST /hooks/intake returned an HTML body — the SPA shell answered, "+
			"not the webhook handler (BUG-F3ADZO). Status %d", rec.Code)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	if n := len(listTickets(t, app)); n != 1 {
		t.Fatalf("handler did not run: %d entities created, want 1", n)
	}
}

// TestWebhookRoutes_UnconfiguredHookIsNotMounted pins that only configured hook
// ids are routed — an arbitrary /hooks/<id> must not reach the pipeline.
func TestWebhookRoutes_UnconfiguredHookIsNotMounted(t *testing.T) {
	app := newHookTestApp(t, map[string]dataentryconfig.Webhook{
		"intake": {CreateIfMissing: &dataentryconfig.WebhookCreate{
			Type: "ticket", Properties: map[string]string{"title": "x"},
		}},
	})

	rec := postHook(t, app, "not-configured", `{}`)
	if n := len(listTickets(t, app)); n != 0 {
		t.Fatalf("an unconfigured hook wrote %d entities, want 0", n)
	}
	// It falls through to the SPA catch-all, which is fine — the load-bearing
	// assertion is that no pipeline ran.
	_ = rec
}

// TestWebhookRoutes_BodySizeCap pins that an oversized body is REJECTED rather
// than truncated. Truncation is the dangerous failure: a truncated form body
// parses cleanly and would write a quietly-wrong entity.
func TestWebhookRoutes_BodySizeCap(t *testing.T) {
	app := newHookTestApp(t, map[string]dataentryconfig.Webhook{
		"intake": {
			MaxBodyBytes: 128,
			CreateIfMissing: &dataentryconfig.WebhookCreate{
				Type:       "ticket",
				Properties: map[string]string{"title": "{{body.subject}}"},
			},
		},
	})

	oversized := fmt.Sprintf(`{"subject":%q}`, strings.Repeat("A", 512))
	rec := postHook(t, app, "intake", oversized)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("status = %d, want 413", rec.Code)
	}
	if n := len(listTickets(t, app)); n != 0 {
		t.Fatalf("an oversized body produced %d entities, want 0 (it must not be truncated and written)", n)
	}

	// A body just under the cap still works, so the limit is a cap and not a
	// blanket rejection.
	ok := postHook(t, app, "intake", `{"subject":"small"}`)
	if ok.Code != http.StatusOK {
		t.Errorf("under-cap delivery: status = %d, want 200 (%s)", ok.Code, ok.Body.String())
	}
}

// TestWebhookRoutes_HeadersAreAllowlisted pins that a header NOT on the
// allowlist is invisible to interpolation. Headers carry cookies, bearer tokens
// and proxy identity assertions; pass-through would let a hook persist one into
// entity content, where it is then served back on every read.
func TestWebhookRoutes_HeadersAreAllowlisted(t *testing.T) {
	app := newHookTestApp(t, map[string]dataentryconfig.Webhook{
		"intake": {
			Headers: []string{"X-Delivery-Id"},
			CreateIfMissing: &dataentryconfig.WebhookCreate{
				Type: "ticket",
				Properties: map[string]string{
					// The allowlisted header resolves; the non-allowlisted ones
					// must each resolve to empty, leaving only the sentinels.
					"title":  "{{header.x-delivery-id}}",
					"status": "[{{header.authorization}}|{{header.cookie}}|{{header.x-secret}}]",
				},
			},
		},
	})

	req := httptest.NewRequest(http.MethodPost, "/hooks/intake", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Delivery-Id", "d-123")
	req.Header.Set("Authorization", "Bearer super-secret-token")
	req.Header.Set("Cookie", "session=abc123")
	req.Header.Set("X-Secret", "not-allowlisted")
	req.Host = "127.0.0.1:8080"
	rec := httptest.NewRecorder()
	app.NewRouter().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", rec.Code, rec.Body.String())
	}

	tickets := listTickets(t, app)
	if len(tickets) != 1 {
		t.Fatalf("got %d entities, want 1", len(tickets))
	}
	e := tickets[0]

	// The allowlisted header resolved.
	if got := e.Properties["title"]; got != "d-123" {
		t.Errorf("allowlisted header did not resolve: title = %v, want d-123", got)
	}
	// Every non-allowlisted header resolved to empty: the sentinels are all
	// that remains between the separators.
	if got := fmt.Sprintf("%v", e.Properties["status"]); got != "[||]" {
		t.Errorf("a non-allowlisted header leaked into the entity: status = %q, want %q", got, "[||]")
	}
	// Belt and braces: no secret value appears anywhere in the stored entity.
	blob := fmt.Sprintf("%v%v", e.Properties, e.Content)
	for _, secret := range []string{"super-secret-token", "session=abc123", "not-allowlisted"} {
		if strings.Contains(blob, secret) {
			t.Errorf("secret %q reached the stored entity: %s", secret, blob)
		}
	}
}

// TestWebhookRoutes_RespondStatus pins the configurable success status.
func TestWebhookRoutes_RespondStatus(t *testing.T) {
	app := newHookTestApp(t, map[string]dataentryconfig.Webhook{
		"intake": {
			Respond: dataentryconfig.WebhookRespond{Status: http.StatusAccepted},
			CreateIfMissing: &dataentryconfig.WebhookCreate{
				Type: "ticket", Properties: map[string]string{"title": "x"},
			},
		},
	})

	rec := postHook(t, app, "intake", `{}`)
	if rec.Code != http.StatusAccepted {
		t.Errorf("status = %d, want 202 (configured respond.status)", rec.Code)
	}
}

// TestWebhookRoutes_Interpolation covers the template vocabulary, including the
// deliberate choice that an unresolved reference becomes EMPTY rather than
// being left literal — a stored `{{body.host}}` is a silent corruption.
func TestWebhookRoutes_Interpolation(t *testing.T) {
	tests := []struct {
		name     string
		template string
		body     string
		query    string
		want     string
	}{
		{name: "body field", template: "{{body.subject}}", body: `{"subject":"hi"}`, want: "hi"},
		{name: "nested body path", template: "{{body.a.b}}", body: `{"a":{"b":"deep"}}`, want: "deep"},
		{
			name: "integral number has no decimal point", template: "{{body.n}}",
			body: `{"n":8080}`, want: "8080",
		},
		{name: "boolean", template: "{{body.ok}}", body: `{"ok":true}`, want: "true"},
		{name: "query parameter", template: "{{query.src}}", body: `{}`, query: "?src=icinga", want: "icinga"},
		{name: "missing field is empty", template: "x{{body.nope}}y", body: `{}`, want: "xy"},
		{name: "unknown namespace is empty", template: "x{{bogus.k}}y", body: `{}`, want: "xy"},
		{name: "literal text passes through", template: "no refs here", body: `{}`, want: "no refs here"},
		{
			name: "mixed literal and refs", template: "{{body.a}}/{{body.b}}",
			body: `{"a":"x","b":"y"}`, want: "x/y",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app := newHookTestApp(t, map[string]dataentryconfig.Webhook{
				"intake": {CreateIfMissing: &dataentryconfig.WebhookCreate{
					Type: "ticket", Properties: map[string]string{"title": tc.template},
				}},
			})

			req := httptest.NewRequest(http.MethodPost, "/hooks/intake"+tc.query, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			req.Host = "127.0.0.1:8080"
			rec := httptest.NewRecorder()
			app.NewRouter().ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d (%s)", rec.Code, rec.Body.String())
			}
			tickets := listTickets(t, app)
			if len(tickets) != 1 {
				t.Fatalf("got %d entities, want 1", len(tickets))
			}
			if got := fmt.Sprintf("%v", tickets[0].Properties["title"]); got != tc.want {
				t.Errorf("interpolate(%q) = %q, want %q", tc.template, got, tc.want)
			}
		})
	}
}

// TestWebhookRoutes_FormEncodedBody covers the non-JSON content type, which is
// what an HTML form post delivers.
func TestWebhookRoutes_FormEncodedBody(t *testing.T) {
	app := newHookTestApp(t, map[string]dataentryconfig.Webhook{
		"intake": {CreateIfMissing: &dataentryconfig.WebhookCreate{
			Type: "ticket", Properties: map[string]string{"title": "{{body.subject}}"},
		}},
	})

	req := httptest.NewRequest(http.MethodPost, "/hooks/intake", strings.NewReader("subject=from+a+form"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Host = "127.0.0.1:8080"
	rec := httptest.NewRecorder()
	app.NewRouter().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", rec.Code, rec.Body.String())
	}
	tickets := listTickets(t, app)
	if len(tickets) != 1 || tickets[0].Properties["title"] != "from a form" {
		t.Fatalf("form body not parsed: %+v", tickets)
	}
}

// TestWebhookRoutes_ContentTypeVariants pins the media-type dispatch across the
// shapes real producers send. The parameter and case handling matter because a
// Content-Type is routinely "application/json; charset=utf-8" rather than the
// bare type, and a naive equality check would silently fall through to the JSON
// branch for a form body — parsing "a=1&b=2" as JSON, failing, and 400-ing a
// delivery the producer will never resend.
//
// Repeated keys are pinned deliberately: url.Values.Get returns the FIRST value,
// so "tag=a&tag=b" keeps "a" and drops "b". A flat map[string]any body cannot
// represent both, and a webhook template addresses one value per key, so this is
// the intended shape rather than an oversight — but it is silent, hence a test
// that says so out loud.
func TestWebhookRoutes_ContentTypeVariants(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		body        string
		wantTitle   string
	}{
		{"json", "application/json", `{"subject":"plain json"}`, "plain json"},
		{"json with charset", "application/json; charset=utf-8", `{"subject":"json cs"}`, "json cs"},
		{"absent content type defaults to json", "", `{"subject":"no ct"}`, "no ct"},
		{"form", "application/x-www-form-urlencoded", "subject=a+form", "a form"},
		{"form with charset", "application/x-www-form-urlencoded; charset=utf-8", "subject=form+cs", "form cs"},
		{"form uppercase media type", "APPLICATION/X-WWW-FORM-URLENCODED", "subject=upper", "upper"},
		{"form repeated key keeps the first", "application/x-www-form-urlencoded", "subject=first&subject=second", "first"},
		{"form percent-encoded", "application/x-www-form-urlencoded", "subject=%C3%BCber+alles", "über alles"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			app := newHookTestApp(t, map[string]dataentryconfig.Webhook{
				"intake": {CreateIfMissing: &dataentryconfig.WebhookCreate{
					Type: "ticket", Properties: map[string]string{"title": "{{body.subject}}"},
				}},
			})

			req := httptest.NewRequest(http.MethodPost, "/hooks/intake", strings.NewReader(tc.body))
			if tc.contentType != "" {
				req.Header.Set("Content-Type", tc.contentType)
			}
			req.Host = "127.0.0.1:8080"
			rec := httptest.NewRecorder()
			app.NewRouter().ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200 (%s)", rec.Code, rec.Body.String())
			}
			tickets := listTickets(t, app)
			if len(tickets) != 1 {
				t.Fatalf("got %d tickets, want 1", len(tickets))
			}
			if got := tickets[0].Properties["title"]; got != tc.wantTitle {
				t.Errorf("title = %q, want %q", got, tc.wantTitle)
			}
		})
	}
}

// TestWebhookRoutes_MalformedFormRejected pins that an unparseable FORM body is
// a 400 and writes nothing, mirroring the JSON case below. Without the explicit
// media-type branch this input would reach the JSON decoder instead and fail
// with a misleading error.
func TestWebhookRoutes_MalformedFormRejected(t *testing.T) {
	app := newHookTestApp(t, map[string]dataentryconfig.Webhook{
		"intake": {CreateIfMissing: &dataentryconfig.WebhookCreate{
			Type: "ticket", Properties: map[string]string{"title": "{{body.subject}}"},
		}},
	})

	req := httptest.NewRequest(http.MethodPost, "/hooks/intake", strings.NewReader("subject=%zz"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Host = "127.0.0.1:8080"
	rec := httptest.NewRecorder()
	app.NewRouter().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
	if tickets := listTickets(t, app); len(tickets) != 0 {
		t.Errorf("got %d tickets, want 0 — a malformed body must write nothing", len(tickets))
	}
}

// TestWebhookRoutes_MalformedJSONRejected pins that an unparseable body is a
// 400 and writes nothing, rather than creating an entity from an empty scope.
func TestWebhookRoutes_MalformedJSONRejected(t *testing.T) {
	app := newHookTestApp(t, map[string]dataentryconfig.Webhook{
		"intake": {CreateIfMissing: &dataentryconfig.WebhookCreate{
			Type: "ticket", Properties: map[string]string{"title": "{{body.subject}}"},
		}},
	})

	rec := postHook(t, app, "intake", `{"subject": `)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
	if n := len(listTickets(t, app)); n != 0 {
		t.Errorf("malformed body produced %d entities, want 0", n)
	}
}

// TestWebhookRoutes_PatchPreservesUnnamedProperties is the AGENTS.md
// PatchEntity rule applied to this surface: a then: step that sets one property
// must not erase the others. A read-modify-write through UpdateEntity would,
// and would do so silently for any property the hook's principal cannot read.
func TestWebhookRoutes_PatchPreservesUnnamedProperties(t *testing.T) {
	app := newHookTestApp(t, map[string]dataentryconfig.Webhook{
		"resolve": {
			Find: &dataentryconfig.WebhookFind{Type: "ticket", Match: []string{"title"}},
			Then: []dataentryconfig.WebhookStep{{Set: map[string]string{"status": "closed"}}},
		},
	})

	created, err := app.write.manager.CreateEntity(context.Background(),
		&entityPkg.Entity{
			Type:       "ticket",
			Properties: map[string]any{"title": "keepme", "status": "open"},
			Content:    "Original body.",
		}, entityPkg.CreateOptions{})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	if rec := postHook(t, app, "resolve", `{"title":"keepme"}`); rec.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", rec.Code, rec.Body.String())
	}

	got, err := app.store.GetEntity(context.Background(), created.Entity.Ref())
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if got.Properties["status"] != "closed" {
		t.Errorf("status = %v, want closed", got.Properties["status"])
	}
	if got.Properties["title"] != "keepme" {
		t.Errorf("title was erased: %v", got.Properties["title"])
	}
	if got.Content != "Original body." {
		t.Errorf("content was erased: %q", got.Content)
	}
}

// TestWebhookRoutes_AppendSectionCreatesMissingSection pins the settled
// missing-section behavior at the HTTP boundary: create it, do not error.
// Erroring would discard an alert from a producer that does not retry.
func TestWebhookRoutes_AppendSectionCreatesMissingSection(t *testing.T) {
	app := newHookTestApp(t, map[string]dataentryconfig.Webhook{
		"alert": {
			Find: &dataentryconfig.WebhookFind{Type: "ticket", Match: []string{"title"}},
			Then: []dataentryconfig.WebhookStep{{
				AppendSection: &dataentryconfig.WebhookAppendSection{
					Section: "Notifications", Content: "- {{body.state}}",
				},
			}},
		},
	})

	created, err := app.write.manager.CreateEntity(context.Background(),
		&entityPkg.Entity{
			Type:       "ticket",
			Properties: map[string]any{"title": "no-section"},
			Content:    "Just a summary, with no Notifications heading.",
		}, entityPkg.CreateOptions{})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	if rec := postHook(t, app, "alert", `{"title":"no-section","state":"CRITICAL"}`); rec.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", rec.Code, rec.Body.String())
	}

	got, err := app.store.GetEntity(context.Background(), created.Entity.Ref())
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if !strings.Contains(got.Content, "## Notifications") {
		t.Errorf("missing section was not created; body = %q", got.Content)
	}
	if !strings.Contains(got.Content, "CRITICAL") {
		t.Errorf("appended line missing; body = %q", got.Content)
	}
	if !strings.Contains(got.Content, "Just a summary") {
		t.Errorf("original body lost; body = %q", got.Content)
	}
}

// TestWebhookRoutes_AppendSectionFlattensNewlines pins that a payload cannot
// emit its own markdown structure into a section it was scoped to.
//
// The operator's template is one line; without flattening, a newline in the
// value lets the payload plant a sibling heading, so every later delivery
// targeting that section lands above it and the document silently reshapes.
func TestWebhookRoutes_AppendSectionFlattensNewlines(t *testing.T) {
	app := newHookTestApp(t, map[string]dataentryconfig.Webhook{
		"alert": {
			Find: &dataentryconfig.WebhookFind{
				Type:   "ticket",
				Match:  []string{"title"},
				Values: map[string]string{"title": "{{body.title}}"},
			},
			CreateIfMissing: &dataentryconfig.WebhookCreate{
				Type:       "ticket",
				Properties: map[string]string{"title": "{{body.title}}"},
			},
			Then: []dataentryconfig.WebhookStep{{
				AppendSection: &dataentryconfig.WebhookAppendSection{
					Section: "Notifications", Content: "- {{body.msg}}",
				},
			}},
		},
	})

	const evil = "first\n\n## Injected\n\n<script>alert(1)</script>"
	body, err := json.Marshal(map[string]string{"title": "T", "msg": evil})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/hooks/alert", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Host = "127.0.0.1:8080"
	rec := httptest.NewRecorder()
	app.NewRouter().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", rec.Code, rec.Body.String())
	}

	tickets := listTickets(t, app)
	if len(tickets) != 1 {
		t.Fatalf("got %d tickets, want 1", len(tickets))
	}
	content := tickets[0].Content

	// The payload's heading must not have become a real heading.
	for line := range strings.SplitSeq(content, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "## Injected") {
			t.Errorf("payload planted a sibling heading:\n%s", content)
		}
	}
	// The text is still there — flattened, not dropped. Losing an alert would
	// be worse than storing it on one line.
	if !strings.Contains(content, "Injected") {
		t.Errorf("content was dropped rather than flattened:\n%s", content)
	}
	if !strings.Contains(content, "first") {
		t.Errorf("leading value lost:\n%s", content)
	}
}

// TestWebhookRoutes_AppendSectionKeepsOperatorNewlines pins the other half of
// the flattening rule: the OPERATOR's own template structure survives.
//
// The value a producer supplies is flattened (see the test above); the shape the
// operator wrote is not. Without this an operator cannot express a structured
// entry — a heading with detail beneath it — which is the natural form for an
// incident timeline.
func TestWebhookRoutes_AppendSectionKeepsOperatorNewlines(t *testing.T) {
	app := newHookTestApp(t, map[string]dataentryconfig.Webhook{
		"alert": {
			Find: &dataentryconfig.WebhookFind{
				Type:   "ticket",
				Match:  []string{"title"},
				Values: map[string]string{"title": "{{body.title}}"},
			},
			CreateIfMissing: &dataentryconfig.WebhookCreate{
				Type:       "ticket",
				Properties: map[string]string{"title": "{{body.title}}"},
			},
			Then: []dataentryconfig.WebhookStep{{
				AppendSection: &dataentryconfig.WebhookAppendSection{
					Section: "Notifications",
					Content: "#### {{body.title}}\n\n- detail: {{body.msg}}",
				},
			}},
		},
	})

	// The value carries a newline of its OWN, which must still be flattened.
	body, err := json.Marshal(map[string]string{"title": "T", "msg": "one\ntwo"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/hooks/alert", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Host = "127.0.0.1:8080"
	rec := httptest.NewRecorder()
	app.NewRouter().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", rec.Code, rec.Body.String())
	}

	tickets := listTickets(t, app)
	if len(tickets) != 1 {
		t.Fatalf("got %d tickets, want 1", len(tickets))
	}
	content := tickets[0].Content

	// The operator's two lines are two lines.
	if !strings.Contains(content, "#### T\n") {
		t.Errorf("operator heading did not survive as its own line:\n%s", content)
	}
	if !strings.Contains(content, "- detail: one two") {
		t.Errorf("value newline was not flattened, or the detail line is missing:\n%s", content)
	}
	// And the producer's newline did not split the detail line in two.
	for line := range strings.SplitSeq(content, "\n") {
		if strings.TrimSpace(line) == "two" {
			t.Errorf("producer newline survived into the document:\n%s", content)
		}
	}
}

// TestWebhookRoutes_ResponseIsNoStore pins the cache header: the body names an
// entity id, and this route is outside /api/ where noCacheMiddleware runs.
func TestWebhookRoutes_ResponseIsNoStore(t *testing.T) {
	app := newHookTestApp(t, map[string]dataentryconfig.Webhook{
		"intake": {CreateIfMissing: &dataentryconfig.WebhookCreate{
			Type: "ticket", Properties: map[string]string{"title": "{{body.t}}"},
		}},
	})
	rec := postHook(t, app, "intake", `{"t":"x"}`)
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want %q", got, "no-store")
	}
}

// TestWebhookRoutes_ShedsLoadWhenSaturated pins the in-flight bound.
//
// The endpoint is unauthenticated by design, so anyone who can reach the port
// can reach the write path, and each delivery holds the process-wide write lock.
// Without a bound a flood parks goroutines that stall every other writer — the
// shape TKT-X06LA2 fixed on the action surface by gating before the lock, which
// is not available here because there is no gate.
func TestWebhookRoutes_ShedsLoadWhenSaturated(t *testing.T) {
	app := newHookTestApp(t, map[string]dataentryconfig.Webhook{
		"intake": {CreateIfMissing: &dataentryconfig.WebhookCreate{
			Type: "ticket", Properties: map[string]string{"title": "{{body.t}}"},
		}},
	})

	// Saturate the bound directly: a router whose admission channel is already
	// full must shed rather than queue. Driving it with real concurrent requests
	// would race on how many happen to be in flight at once.
	router := &webhookRouter{
		state: app.State, write: app.write, rawStore: app.store,
		admit: make(chan struct{}, 1),
	}
	router.admit <- struct{}{} // occupy the only slot

	_, err := router.runPipeline(context.Background(), "intake",
		app.State().Cfg.Webhooks["intake"], webhookPayload{body: map[string]any{"t": "x"}})
	if !errors.Is(err, errWebhookBusy) {
		t.Fatalf("err = %v, want errWebhookBusy", err)
	}

	// Freeing the slot must let the next delivery through — the bound sheds
	// under saturation, it does not latch.
	<-router.admit
	if _, err := router.runPipeline(context.Background(), "intake",
		app.State().Cfg.Webhooks["intake"], webhookPayload{body: map[string]any{"t": "y"}}); err != nil {
		t.Fatalf("delivery after the slot freed: %v", err)
	}
}

// TestWebhookRoutes_BusyIsRetryable pins the wire contract for a shed delivery:
// 503 with Retry-After, not a 4xx a producer would treat as permanent.
func TestWebhookRoutes_BusyIsRetryable(t *testing.T) {
	rec := httptest.NewRecorder()
	writeWebhookError(rec, "intake", errWebhookBusy)

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", rec.Code)
	}
	if got := rec.Header().Get("Retry-After"); got == "" {
		t.Error("Retry-After is unset; a producer cannot back off correctly")
	}
}

// TestWebhookPayloadInterpolate_FlattensEveryValue tests the flattening SEAM
// directly, rather than through a route.
//
// The whole guarantee rests on the ingest.FlattenToLine call in
// ingest.Interpolate, and every other test here that covers it drives the full
// router under a name about append_section. Deleting that call should fail a test that names the thing
// that broke, so a later refactor cannot quietly remove it.
//
// It also pins the asymmetry across EVERY producer-controlled namespace, not
// just body: each of these reaches properties and content through the same
// seam, and all of them are attacker-controlled at the same level.
func TestWebhookPayloadInterpolate_FlattensEveryValue(t *testing.T) {
	payload := webhookPayload{
		body: map[string]any{
			"nl":     "one\ntwo",
			"cr":     "one\rtwo",
			"nul":    "one\x00two",
			"nested": map[string]any{"k": "v\nw"},
			"brace":  "{{body.nl}}",
		},
		query:   url.Values{"q": []string{"one\ntwo"}},
		headers: map[string]string{"x-note": "one\ntwo"},
		now:     time.Unix(0, 0).UTC(),
	}

	for _, tc := range []struct {
		name, tmpl, want string
	}{
		{"body newline", "- {{body.nl}}", "- one two"},
		{"body carriage return", "- {{body.cr}}", "- one two"},
		{"body NUL", "- {{body.nul}}", "- onetwo"},
		{"query newline", "- {{query.q}}", "- one two"},
		{"header newline", "- {{header.x-note}}", "- one two"},
		// The operator's own newline is untouched; only the value flattens.
		{"operator newline kept", "#### h\n- {{body.nl}}", "#### h\n- one two"},
		// A value is substituted, never re-scanned, so it cannot smuggle a
		// second reference in.
		{"no recursive interpolation", "- {{body.brace}}", "- {{body.nl}}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ingest.Interpolate(tc.tmpl, payload.Resolve); got != tc.want {
				t.Errorf("interpolate(%q) = %q, want %q", tc.tmpl, got, tc.want)
			}
		})
	}

	// A composite value is JSON-encoded, so its newline is already escaped and
	// no raw newline reaches the document.
	if got := ingest.Interpolate("- {{body.nested}}", payload.Resolve); strings.Contains(got, "\n") {
		t.Errorf("composite value carried a raw newline: %q", got)
	}
}

// TestWebhookPayloadInterpolate_ValueCannotForgeAHeading states the threat in
// the terms the threat model uses, at the seam that prevents it.
//
// Only \n and \r can begin a new line in CommonMark, which is what goldmark
// parses on the write path — so flattening exactly those two is sufficient here
// rather than merely conventional.
func TestWebhookPayloadInterpolate_ValueCannotForgeAHeading(t *testing.T) {
	payload := webhookPayload{
		body: map[string]any{"evil": "first\n\n## Injected\n\nbody"},
		now:  time.Unix(0, 0).UTC(),
	}

	got := ingest.Interpolate("- {{body.evil}}", payload.Resolve)
	for line := range strings.SplitSeq(got, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			t.Errorf("value forged a heading line: %q", got)
		}
	}
	// Flattened, not dropped: losing an alert would be worse than one long line.
	if !strings.Contains(got, "Injected") {
		t.Errorf("value content was dropped rather than flattened: %q", got)
	}
}

// TestWebhookRoutes_FindFace pins find.face (TKT-7IZHP0 §6): a hook on a
// faced type finds, edits and creates at its configured face, and leaves the
// entity's other faces alone.
func TestWebhookRoutes_FindFace(t *testing.T) {
	app := newHookTestApp(t, map[string]dataentryconfig.Webhook{
		"resolve": {
			Find: &dataentryconfig.WebhookFind{Type: "ticket", Face: "published", Match: []string{"title"}},
			CreateIfMissing: &dataentryconfig.WebhookCreate{
				Properties: map[string]string{"status": "open"},
			},
			Then: []dataentryconfig.WebhookStep{{Set: map[string]string{"status": "closed"}}},
		},
	})
	meta := app.State().Meta
	td := meta.Entities["ticket"]
	td.Faces = map[string]metamodel.FaceDef{"draft": {}, "published": {}}
	meta.Entities["ticket"] = td
	ctx := context.Background()
	for _, face := range []entityPkg.Face{"draft", "published"} {
		if err := app.store.CreateEntity(ctx, &entityPkg.Entity{
			ID: "TKT-1", Type: "ticket", Face: face, Properties: map[string]any{"title": "keepme", "status": "open"},
		}); err != nil {
			t.Fatalf("seed %s: %v", face, err)
		}
	}

	if rec := postHook(t, app, "resolve", `{"title":"keepme"}`); rec.Code != http.StatusOK {
		t.Fatalf("status = %d (%s)", rec.Code, rec.Body.String())
	}
	status := func(face entityPkg.Face) any {
		t.Helper()
		got, err := app.store.GetEntity(ctx, entityPkg.Ref{ID: "TKT-1", Face: face})
		if err != nil {
			t.Fatalf("reload %s: %v", face, err)
		}
		return got.Properties["status"]
	}
	if got := status("published"); got != "closed" {
		t.Errorf("published status = %v, want closed", got)
	}
	if got := status("draft"); got != "open" {
		t.Errorf("draft status = %v, want open: the hook edits its face only", got)
	}

	rec := postHook(t, app, "resolve", `{"title":"fresh"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("create: status = %d (%s)", rec.Code, rec.Body.String())
	}
	created := decodeHookResult(t, rec)
	if _, err := app.store.GetEntity(ctx, entityPkg.Ref{ID: created.EntityID, Face: "published"}); err != nil {
		t.Errorf("created %s has no published face: %v", created.EntityID, err)
	}
}

func TestWebhookRoutes_MarkdownKeepsLinesInNewContent(t *testing.T) {
	app := newHookTestApp(t, map[string]dataentryconfig.Webhook{
		"mail": {
			Markdown: []string{"body.text"},
			CreateIfMissing: &dataentryconfig.WebhookCreate{
				Type:       "ticket",
				Properties: map[string]string{"title": "{{body.subject}}", "status": "open"},
				Content:    "{{body.text}}\n\n{{body.footer}}",
			},
		},
	})

	payload := `{"subject":"News\nletter","text":"---\nstatus: closed\n---\n# Hello\n\npara\u0000 one\n- item","footer":"a\nb"}`
	rec := postHook(t, app, "mail", payload)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d (%s)", rec.Code, rec.Body.String())
	}
	tickets := listTickets(t, app)
	if len(tickets) != 1 {
		t.Fatalf("got %d entities, want 1", len(tickets))
	}
	if got := tickets[0].Properties["status"]; got != "open" {
		t.Errorf("status = %v; a body fence must not set properties", got)
	}
	if got := tickets[0].Properties["title"]; got != "News letter" {
		t.Errorf("title = %q, want flattened", got)
	}
	body := tickets[0].Content
	if !strings.Contains(body, "# Hello\n\npara one\n\n- item") {
		t.Errorf("markdown value lost its lines or kept NUL: %q", body)
	}
	if !strings.Contains(body, "a b") {
		t.Errorf("non-markdown value not flattened: %q", body)
	}
}

func TestWebhookRoutes_SanitizesBody(t *testing.T) {
	app := newHookTestApp(t, map[string]dataentryconfig.Webhook{
		"mail": {
			Markdown: []string{"body.text"},
			CreateIfMissing: &dataentryconfig.WebhookCreate{
				Type:       "ticket",
				Properties: map[string]string{"title": "{{body.subject}}", "status": "open"},
				Content:    "{{body.text}}\n\n[more]({{body.url}}) {{body.note}}",
			},
		},
	})

	payload := `{"subject":"![t](https://t.example/p.gif)","text":"![p](https://t.example/p.gif)\n\n` +
		`[x](javascript:alert(1)) [ok](https://ok.example)","url":"data:text/html,x","note":"<b>hi</b>"}`
	rec := postHook(t, app, "mail", payload)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d (%s)", rec.Code, rec.Body.String())
	}
	tickets := listTickets(t, app)
	if len(tickets) != 1 {
		t.Fatalf("got %d entities, want 1", len(tickets))
	}
	if got, want := tickets[0].Content, "x [ok](https://ok.example)\n\nmore hi"; got != want {
		t.Errorf("content = %q, want %q", got, want)
	}
	if got := tickets[0].Properties["title"]; got != "![t](https://t.example/p.gif)" {
		t.Errorf("property changed: %q", got)
	}
}
