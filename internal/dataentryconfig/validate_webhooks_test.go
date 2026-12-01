package dataentryconfig

import (
	"strings"
	"sync"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// hookTestMeta is a metamodel with the properties the hooks below reference.
func hookTestMeta() *metamodel.Metamodel {
	return &metamodel.Metamodel{
		Entities: map[string]metamodel.EntityDef{
			"incident": {
				Label: "Incident",
				Properties: map[string]metamodel.PropertyDef{
					"title":   {Type: "string"},
					"host":    {Type: "string"},
					"service": {Type: "string"},
					"status":  {Type: "string"},
				},
			},
		},
	}
}

// TestValidateWebhooks covers the load-time contract. Every case here is a LOAD
// ERROR by design: a webhook that silently misfires loses data from a producer
// that generally does not retry, so failing the load is the safe direction.
func TestValidateWebhooks(t *testing.T) {
	tests := []struct {
		name    string
		hooks   map[string]Webhook
		wantErr string // substring; empty means the config must validate
	}{
		{
			name: "valid find-or-create",
			hooks: map[string]Webhook{"icinga-alert": {
				Find: &WebhookFind{Type: "incident", Match: []string{"host", "service"}},
				CreateIfMissing: &WebhookCreate{
					Properties: map[string]string{"title": "{{body.host}}", "status": "open"},
				},
				Then: []WebhookStep{{
					AppendSection: &WebhookAppendSection{Section: "Notifications", Content: "- {{body.state}}"},
				}},
			}},
		},
		{
			name: "valid always-create",
			hooks: map[string]Webhook{"intake": {
				CreateIfMissing: &WebhookCreate{
					Type: "incident", Properties: map[string]string{"title": "{{body.subject}}"},
				},
			}},
		},
		{
			name: "valid find-and-update-only needs no match key",
			hooks: map[string]Webhook{"resolve": {
				Find: &WebhookFind{Type: "incident", Match: []string{"host"}},
				Then: []WebhookStep{{Set: map[string]string{"status": "closed"}}},
			}},
		},
		{
			name:    "hook id with a path separator is refused",
			hooks:   map[string]Webhook{"bad/id": {CreateIfMissing: &WebhookCreate{Type: "incident"}}},
			wantErr: "invalid hook ID",
		},
		{
			name:    "hook id with traversal is refused",
			hooks:   map[string]Webhook{"..": {CreateIfMissing: &WebhookCreate{Type: "incident"}}},
			wantErr: "invalid hook ID",
		},
		{
			name:    "hook id with uppercase is refused",
			hooks:   map[string]Webhook{"Alert": {CreateIfMissing: &WebhookCreate{Type: "incident"}}},
			wantErr: "invalid hook ID",
		},
		{
			name:    "neither find nor create is refused",
			hooks:   map[string]Webhook{"empty": {}},
			wantErr: "neither find nor create_if_missing",
		},
		{
			name:    "unknown find type is refused",
			hooks:   map[string]Webhook{"h": {Find: &WebhookFind{Type: "nope", Match: []string{"host"}}}},
			wantErr: "is not a known entity type",
		},
		{
			name:    "unknown create type is refused",
			hooks:   map[string]Webhook{"h": {CreateIfMissing: &WebhookCreate{Type: "nope"}}},
			wantErr: "is not a known entity type",
		},
		{
			name: "unknown match property is refused",
			hooks: map[string]Webhook{"h": {
				Find: &WebhookFind{Type: "incident", Match: []string{"nosuchprop"}},
			}},
			wantErr: "unknown property",
		},
		{
			name: "unknown created property is refused",
			hooks: map[string]Webhook{"h": {
				CreateIfMissing: &WebhookCreate{Type: "incident", Properties: map[string]string{"bogus": "x"}},
			}},
			wantErr: "unknown property",
		},
		{
			// The core of the three-workflow rule: a match key is required only
			// when a create can happen, or every delivery mints a duplicate.
			name: "create_if_missing without a match key is refused",
			hooks: map[string]Webhook{"h": {
				Find:            &WebhookFind{Type: "incident"},
				CreateIfMissing: &WebhookCreate{Properties: map[string]string{"title": "x"}},
			}},
			wantErr: "a match key is required",
		},
		{
			name: "find.values naming a non-match property is refused",
			hooks: map[string]Webhook{"h": {
				Find: &WebhookFind{
					Type: "incident", Match: []string{"host"},
					Values: map[string]string{"service": "{{body.svc}}"},
				},
			}},
			wantErr: "not in find.match",
		},
		{
			name: "a step with no action is refused",
			hooks: map[string]Webhook{"h": {
				Find: &WebhookFind{Type: "incident", Match: []string{"host"}},
				Then: []WebhookStep{{}},
			}},
			wantErr: "declares no action",
		},
		{
			name: "a step with two actions is refused",
			hooks: map[string]Webhook{"h": {
				Find: &WebhookFind{Type: "incident", Match: []string{"host"}},
				Then: []WebhookStep{{
					AppendSection: &WebhookAppendSection{Section: "S", Content: "c"},
					Set:           map[string]string{"status": "x"},
				}},
			}},
			wantErr: "more than one action",
		},
		{
			name: "append_section without content is refused",
			hooks: map[string]Webhook{"h": {
				Find: &WebhookFind{Type: "incident", Match: []string{"host"}},
				Then: []WebhookStep{{AppendSection: &WebhookAppendSection{Section: "S"}}},
			}},
			wantErr: "requires content",
		},
		{
			name: "set of an unknown property is refused",
			hooks: map[string]Webhook{"h": {
				Find: &WebhookFind{Type: "incident", Match: []string{"host"}},
				Then: []WebhookStep{{Set: map[string]string{"bogus": "x"}}},
			}},
			wantErr: "unknown property",
		},
		{
			name: "a non-2xx respond status is refused",
			hooks: map[string]Webhook{"h": {
				CreateIfMissing: &WebhookCreate{Type: "incident"},
				Respond:         WebhookRespond{Status: 500},
			}},
			wantErr: "must be a 2xx",
		},
		{
			name: "an oversized body cap is refused",
			hooks: map[string]Webhook{"h": {
				CreateIfMissing: &WebhookCreate{Type: "incident"},
				MaxBodyBytes:    1 << 30,
			}},
			wantErr: "exceeds the",
		},
		{
			name: "a negative body cap is refused",
			hooks: map[string]Webhook{"h": {
				CreateIfMissing: &WebhookCreate{Type: "incident"},
				MaxBodyBytes:    -1,
			}},
			wantErr: "must not be negative",
		},
		{
			name: "a malformed header name is refused",
			hooks: map[string]Webhook{"h": {
				CreateIfMissing: &WebhookCreate{Type: "incident"},
				Headers:         []string{"X Bad Header"},
			}},
			wantErr: "not a valid HTTP header name",
		},
		{
			name: "a benign header is allowed",
			hooks: map[string]Webhook{"h": {
				CreateIfMissing: &WebhookCreate{Type: "incident"},
				Headers:         []string{"X-Delivery-Id"},
			}},
		},
		{
			name: "markdown in create content is valid",
			hooks: map[string]Webhook{"mail": {
				Markdown: []string{"body.text"},
				CreateIfMissing: &WebhookCreate{
					Type: "incident", Properties: map[string]string{"title": "{{body.subject}}"},
					Content: "{{body.text}}",
				},
			}},
		},
		{
			name: "markdown entry must be a body reference",
			hooks: map[string]Webhook{"mail": {
				Markdown: []string{"query.text"},
				CreateIfMissing: &WebhookCreate{
					Type: "incident", Properties: map[string]string{"title": "x"},
				},
			}},
			wantErr: `markdown entry "query.text" must be a body reference`,
		},
		{
			name: "markdown entry used in no template is refused",
			hooks: map[string]Webhook{"mail": {
				Markdown: []string{"body.bodytext"},
				CreateIfMissing: &WebhookCreate{
					Type: "incident", Properties: map[string]string{"title": "x"}, Content: "{{body.body_text}}",
				},
			}},
			wantErr: `markdown entry "body.bodytext" is used in no template`,
		},
		{
			name: "markdown entry with surrounding space is refused",
			hooks: map[string]Webhook{"mail": {
				Markdown: []string{"body.text "},
				CreateIfMissing: &WebhookCreate{
					Type: "incident", Properties: map[string]string{"title": "x"},
				},
			}},
			wantErr: `markdown entry "body.text " must be a body reference`,
		},
		{
			name: "markdown in a property is refused",
			hooks: map[string]Webhook{"mail": {
				Markdown: []string{"body.text"},
				CreateIfMissing: &WebhookCreate{
					Type: "incident", Properties: map[string]string{"title": "{{body.text}}"},
				},
			}},
			wantErr: "create_if_missing.properties.title may not use markdown reference {{body.text}}",
		},
		{
			name: "markdown in find.values is refused",
			hooks: map[string]Webhook{"mail": {
				Markdown: []string{"body.text"},
				Find: &WebhookFind{
					Type: "incident", Match: []string{"host"}, Values: map[string]string{"host": "{{body.text}}"},
				},
			}},
			wantErr: "find.values.host may not use markdown reference",
		},
		{
			name: "markdown as a default find.match reference is refused",
			hooks: map[string]Webhook{"mail": {
				Markdown: []string{"body.host"},
				Find:     &WebhookFind{Type: "incident", Match: []string{"host"}},
			}},
			wantErr: `find.match "host" reads markdown reference body.host`,
		},
		{
			name: "markdown in append_section is refused",
			hooks: map[string]Webhook{"mail": {
				Markdown: []string{"body.text"},
				Find:     &WebhookFind{Type: "incident", Match: []string{"host"}},
				Then: []WebhookStep{{
					AppendSection: &WebhookAppendSection{Section: "Log", Content: "- {{body.text}}"},
				}},
			}},
			wantErr: "then[0].append_section.content may not use markdown reference",
		},
		{
			name: "markdown in a set step is refused",
			hooks: map[string]Webhook{"mail": {
				Markdown: []string{"body.text"},
				Find:     &WebhookFind{Type: "incident", Match: []string{"host"}},
				Then:     []WebhookStep{{Set: map[string]string{"title": "{{body.text}}"}}},
			}},
			wantErr: "then[0].set.title may not use markdown reference",
		},
		{
			name: "markdown create content with append_section is refused",
			hooks: map[string]Webhook{"mail": {
				Markdown: []string{"body.text"},
				Find:     &WebhookFind{Type: "incident", Match: []string{"host"}},
				CreateIfMissing: &WebhookCreate{
					Properties: map[string]string{"title": "{{body.host}}"}, Content: "{{body.text}}",
				},
				Then: []WebhookStep{{
					AppendSection: &WebhookAppendSection{Section: "Log", Content: "- {{body.state}}"},
				}},
			}},
			wantErr: "markdown headings could forge the section",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &Config{Webhooks: tc.hooks}
			errs := validateWebhooks(cfg, hookTestMeta())
			joined := strings.Join(errs, "\n")

			if tc.wantErr == "" {
				if len(errs) > 0 {
					t.Fatalf("expected the config to validate, got:\n%s", joined)
				}
				return
			}
			if !strings.Contains(joined, tc.wantErr) {
				t.Fatalf("expected an error containing %q, got:\n%s", tc.wantErr, joined)
			}
		})
	}
}

// TestValidateWebhooks_ForbiddenHeadersRefused pins the credential floor: these
// header names are refused however the operator writes them, because
// interpolating one into entity content persists a secret into the graph where
// it is served back on every read.
func TestValidateWebhooks_ForbiddenHeadersRefused(t *testing.T) {
	forbidden := []string{
		"Authorization",
		"authorization", // case must not evade the check
		"Cookie",
		"Proxy-Authorization",
		"X-Forwarded-User",
		"X-Auth-Request-Access-Token",
		"X-Remote-User",
	}

	for _, header := range forbidden {
		t.Run(header, func(t *testing.T) {
			cfg := &Config{Webhooks: map[string]Webhook{"h": {
				CreateIfMissing: &WebhookCreate{Type: "incident"},
				Headers:         []string{header},
			}}}
			errs := validateWebhooks(cfg, hookTestMeta())
			joined := strings.Join(errs, "\n")
			if !strings.Contains(joined, "may not expose header") {
				t.Fatalf("header %q was accepted; it carries credentials or a proxy-asserted identity.\nErrors: %s",
					header, joined)
			}
		})
	}
}

// TestValidateWebhooks_ErrorsAreDeterministic pins that repeated validation of
// the same config yields the same ordered errors, so a config failure is
// reproducible rather than varying with map iteration order.
func TestValidateWebhooks_ErrorsAreDeterministic(t *testing.T) {
	cfg := &Config{Webhooks: map[string]Webhook{
		"aaa": {Find: &WebhookFind{Type: "nope", Match: []string{"host"}}},
		"bbb": {Find: &WebhookFind{Type: "nope", Match: []string{"host"}}},
		"ccc": {Find: &WebhookFind{Type: "nope", Match: []string{"host"}}},
	}}

	first := strings.Join(validateWebhooks(cfg, hookTestMeta()), "\n")
	for range 8 {
		if got := strings.Join(validateWebhooks(cfg, hookTestMeta()), "\n"); got != first {
			t.Fatalf("validation order is not deterministic:\nfirst:\n%s\nlater:\n%s", first, got)
		}
	}
}

// TestConfig_WebhooksIsAValidTopLevelKey pins that `webhooks:` survives the
// strict unknown-key check — without this the whole feature would be rejected
// at load with "unknown key".
func TestConfig_WebhooksIsAValidTopLevelKey(t *testing.T) {
	if !validTopLevelKeys["webhooks"] {
		t.Fatal("`webhooks` must be a recognized top-level data-entry.yaml key")
	}
}

// TestValidateWebhooks_StepTypesCoverFindAndCreate pins that a then: step is
// checked against BOTH the found type and the created type when a hook declares
// different ones.
//
// Checking only one is wrong in both directions: it refuses a legitimate hook
// whose step targets the created type, and admits a broken one whose step is
// invalid there — which then fails at request time, defeating the load-error
// contract.
func TestValidateWebhooks_StepTypesCoverFindAndCreate(t *testing.T) {
	meta := &metamodel.Metamodel{Entities: map[string]metamodel.EntityDef{
		"alpha": {Properties: map[string]metamodel.PropertyDef{
			"shared": {Type: "string"}, "a_only": {Type: "string"},
		}},
		"beta": {Properties: map[string]metamodel.PropertyDef{
			"shared": {Type: "string"}, "b_only": {Type: "string"},
		}},
	}}

	mismatched := func(set map[string]string) Webhook {
		return Webhook{
			Find:            &WebhookFind{Type: "alpha", Match: []string{"shared"}},
			CreateIfMissing: &WebhookCreate{Type: "beta"},
			Then:            []WebhookStep{{Set: set}},
		}
	}

	tests := []struct {
		name    string
		set     map[string]string
		wantErr bool
	}{
		{"property on both types is accepted", map[string]string{"shared": "x"}, false},
		{"property only on the FOUND type is rejected", map[string]string{"a_only": "x"}, true},
		{"property only on the CREATED type is rejected", map[string]string{"b_only": "x"}, true},
		{"property on neither type is rejected", map[string]string{"nope": "x"}, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			errs := validateWebhooks(&Config{Webhooks: map[string]Webhook{"h": mismatched(tc.set)}}, meta)
			if tc.wantErr && len(errs) == 0 {
				t.Errorf("want a validation error, got none")
			}
			if !tc.wantErr && len(errs) > 0 {
				t.Errorf("want no error, got %v", errs)
			}
		})
	}
}

// TestValidateWebhooks_ForbiddenHeaderFamilies pins the prefix refusal. The
// exact-name list was already incomplete once — it named the DOCUMENTED
// oauth2-proxy spelling while every other proxy's went unprotected.
func TestValidateWebhooks_ForbiddenHeaderFamilies(t *testing.T) {
	for _, header := range []string{
		"Authorization", "Cookie",
		"X-Forwarded-User", "X-Forwarded-Anything-New",
		"X-Auth-Request-Email", "X-Remote-Groups",
		"X-Authentik-Username", "X-Pomerium-Claim-Email",
	} {
		t.Run(header, func(t *testing.T) {
			errs := validateWebhooks(&Config{Webhooks: map[string]Webhook{
				"h": {Headers: []string{header}, CreateIfMissing: &WebhookCreate{Type: "incident"}},
			}}, hookTestMeta())
			if len(errs) == 0 {
				t.Errorf("header %q was accepted; it carries credentials or a proxy-asserted identity", header)
			}
		})
	}

	// A benign header must still be allowed, or the rule is useless.
	errs := validateWebhooks(&Config{Webhooks: map[string]Webhook{
		"h": {Headers: []string{"X-Alert-Source"}, CreateIfMissing: &WebhookCreate{Type: "incident"}},
	}}, hookTestMeta())
	if len(errs) > 0 {
		t.Errorf("benign header rejected: %v", errs)
	}
}

// TestForbidWebhookHeader_RegistersDeploymentPrincipalHeader pins the
// wiring-time hook: the deployment's own -principal-header is an arbitrary
// string the static list cannot name, yet it is the header most certain to
// carry an authenticated identity.
func TestForbidWebhookHeader_RegistersDeploymentPrincipalHeader(t *testing.T) {
	const custom = "X-Pratique-User"
	t.Cleanup(func() { unforbidWebhookHeader(custom) })

	before := validateWebhooks(&Config{Webhooks: map[string]Webhook{
		"h": {Headers: []string{custom}, CreateIfMissing: &WebhookCreate{Type: "incident"}},
	}}, hookTestMeta())
	if len(before) != 0 {
		t.Fatalf("precondition: %q should be accepted before registration, got %v", custom, before)
	}

	ForbidWebhookHeader(custom)

	after := validateWebhooks(&Config{Webhooks: map[string]Webhook{
		"h": {Headers: []string{custom}, CreateIfMissing: &WebhookCreate{Type: "incident"}},
	}}, hookTestMeta())
	if len(after) == 0 {
		t.Errorf("%q was accepted after ForbidWebhookHeader registered it", custom)
	}
}

// TestForbidWebhookHeader_ConcurrentWithLookup pins that registering and
// looking up names from several goroutines is safe: a process that builds
// several apps at once registers each app's principal header.
func TestForbidWebhookHeader_ConcurrentWithLookup(t *testing.T) {
	names := []string{"X-Concurrent-A", "X-Concurrent-B", "X-Concurrent-C", "X-Concurrent-D"}
	t.Cleanup(func() {
		for _, name := range names {
			unforbidWebhookHeader(name)
		}
	})
	var wg sync.WaitGroup
	for _, name := range names {
		wg.Go(func() {
			for range 100 {
				ForbidWebhookHeader(name)
				_ = isForbiddenWebhookHeader(names[0])
			}
		})
	}
	wg.Wait()
	for _, name := range names {
		if !isForbiddenWebhookHeader(name) {
			t.Errorf("%s is not forbidden after registration", name)
		}
	}
}

// unforbidWebhookHeader undoes a test's ForbidWebhookHeader.
func unforbidWebhookHeader(name string) {
	extraForbiddenWebhookHeadersMu.Lock()
	delete(extraForbiddenWebhookHeaders, strings.ToLower(name))
	extraForbiddenWebhookHeadersMu.Unlock()
}

// TestValidateWebhooks_FindFace pins find.face (TKT-7IZHP0 §6): a faced find
// type names the face the hook reads, writes and creates; a faceless one
// names none; a create of another, faced type has no face to write at.
func TestValidateWebhooks_FindFace(t *testing.T) {
	meta := hookTestMeta()
	meta.Entities["policy"] = metamodel.EntityDef{
		Label:      "Policy",
		Faces:      map[string]metamodel.FaceDef{"draft": {}, "published": {}},
		Properties: map[string]metamodel.PropertyDef{"title": {Type: "string"}},
	}
	set := []WebhookStep{{Set: map[string]string{"title": "x"}}}
	tests := []struct {
		name    string
		hook    Webhook
		wantErr string
	}{
		{name: "faced with face", hook: Webhook{
			Find: &WebhookFind{Type: "policy", Face: "draft", Match: []string{"title"}}, Then: set}},
		{name: "faced without face", hook: Webhook{
			Find: &WebhookFind{Type: "policy", Match: []string{"title"}}, Then: set},
			wantErr: "find.face is required: one of draft, published"},
		{name: "undeclared face", hook: Webhook{
			Find: &WebhookFind{Type: "policy", Face: "review", Match: []string{"title"}}, Then: set},
			wantErr: `find.face "review" is not a face of "policy"`},
		{name: "faceless with face", hook: Webhook{
			Find: &WebhookFind{Type: "incident", Face: "draft", Match: []string{"host"}}, Then: set},
			wantErr: `type "incident" declares no faces`},
		{name: "faced create of another type", hook: Webhook{
			Find:            &WebhookFind{Type: "incident", Match: []string{"host"}},
			CreateIfMissing: &WebhookCreate{Type: "policy", Properties: map[string]string{"title": "x"}}},
			wantErr: `create type "policy" declares faces`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			errs := validateWebhooks(&Config{Webhooks: map[string]Webhook{"h": tc.hook}}, meta)
			joined := strings.Join(errs, "\n")
			if tc.wantErr == "" && len(errs) > 0 {
				t.Fatalf("expected the config to validate, got:\n%s", joined)
			}
			if !strings.Contains(joined, tc.wantErr) {
				t.Fatalf("expected an error containing %q, got:\n%s", tc.wantErr, joined)
			}
		})
	}
}
