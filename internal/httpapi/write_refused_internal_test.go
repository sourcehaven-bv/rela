package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// TestWriteWriteRefused_FieldErrors pins that a validation refusal lists
// each failure in errors[], at the property it names, so the SPA can show a
// strict-mode 422 at the field (DEC-OYV2AK).
func TestWriteWriteRefused_FieldErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want []v1.FieldError
	}{
		{
			name: "property and rule failures",
			err: fmt.Errorf("wrapped: %w", &entitymanager.ValidationError{Errors: []*metamodel.ValidationError{
				{Type: metamodel.ValidationErrorRequired, Property: "naam", Message: "naam is required"},
				{Type: metamodel.ValidationErrorInvalidValue, Property: "a/b~c", Message: "not an allowed value"},
				{Type: metamodel.ValidationErrorRule, Message: `validation rule "r" is not satisfied`},
				{Type: metamodel.ValidationErrorRule, Message: `validation rule "s" is not satisfied: Pick one.`,
					Fields: []string{"a", "b"}, Description: "Pick one."},
			}}),
			want: []v1.FieldError{
				{Source: v1.ErrorSource{Pointer: "/properties/naam"}, Code: "required", Detail: "naam is required"},
				{Source: v1.ErrorSource{Pointer: "/properties/a~1b~0c"}, Code: "invalid_value",
					Detail: "not an allowed value"},
				{Source: v1.ErrorSource{Pointer: ""}, Code: "rule", Detail: `validation rule "r" is not satisfied`},
				{Source: v1.ErrorSource{Pointer: ""}, Code: "rule", Detail: `validation rule "s" is not satisfied: Pick one.`,
					Fields: []string{"a", "b"}, Message: "Pick one."},
			},
		},
		{
			name: "a refusal that is not a validation error",
			err:  fmt.Errorf("upsert: %w", entitymanager.ErrTypeImmutable),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			writeWriteRefused(rec, httptest.NewRequest(http.MethodPost, "/api/v1/verwerkingen", http.NoBody), tc.err)
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422", rec.Code)
			}
			var got v1.Error
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got.Type != "https://rela.dev/errors/validation_failed" {
				t.Errorf("type = %q", got.Type)
			}
			if len(got.Errors) != len(tc.want) {
				t.Fatalf("errors = %+v, want %+v", got.Errors, tc.want)
			}
			for i := range tc.want {
				if !reflect.DeepEqual(got.Errors[i], tc.want[i]) {
					t.Errorf("errors[%d] = %+v, want %+v", i, got.Errors[i], tc.want[i])
				}
			}
		})
	}
}

// TestWriteWriteRefused_Hook pins the two outcomes of a before-save hook:
// a refusal is a 422 with its message, a failure a 500 without details.
func TestWriteWriteRefused_Hook(t *testing.T) {
	refusal := &entitymanager.ValidationError{Errors: []*metamodel.ValidationError{
		{Type: metamodel.ValidationErrorHook, Message: "use a company address"},
	}}
	rec := httptest.NewRecorder()
	writeWriteRefused(rec, httptest.NewRequest(http.MethodPost, "/api/v1/people", http.NoBody), refusal)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "use a company address") {
		t.Errorf("refusal: %d %s", rec.Code, rec.Body.String())
	}
	failed := fmt.Errorf("%w for person: lua line 3", entitymanager.ErrHookFailed)
	rec = httptest.NewRecorder()
	writeWriteRefused(rec, httptest.NewRequest(http.MethodPost, "/api/v1/people", http.NoBody), failed)
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "line 3") {
		t.Errorf("failure: %d %s", rec.Code, rec.Body.String())
	}
}
