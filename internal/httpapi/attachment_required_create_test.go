package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

const requiredFileMetaYAML = `
entities:
  signoff:
    label: Sign-off
    id_type: sequential
    id_prefix: SIGN
    properties:
      title:
        type: string
        required: true
      document:
        type: file
        required: true
        accept: [text/plain]
`

func newRequiredFileApp(t *testing.T) *App {
	t.Helper()
	meta, err := metamodel.Parse([]byte(requiredFileMetaYAML))
	if err != nil {
		t.Fatalf("parse metamodel: %v", err)
	}
	cfg := &dataentryconfig.Config{
		App:        dataentryconfig.AppConfig{Name: "Test App"},
		Forms:      make(map[string]dataentryconfig.Form),
		Lists:      make(map[string]dataentryconfig.List),
		Views:      make(map[string]dataentryconfig.ViewConfig),
		Kanbans:    make(map[string]dataentryconfig.Kanban),
		Navigation: []dataentryconfig.NavigationEntry{},
	}
	return newAppFromParts(cfg, meta, newFixture())
}

// TestV1CreateEntity_RequiredFileThenUpload pins the server half of the
// two-phase create with a required file property (BUG-L1DHC5, e2e
// attachments-create "a required file property"): the create without the
// file is accepted with a soft required_property_unset warning, and the
// upload that follows sets the property.
func TestV1CreateEntity_RequiredFileThenUpload(t *testing.T) {
	app := newRequiredFileApp(t)

	created := routeJSON(t, app, http.MethodPost, "/api/v1/signoffs", `{"properties":{"title":"Needs sign-off"}}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create without the file: status = %d, want 201; body = %s", created.Code, created.Body.String())
	}
	var createdEntity v1.Entity
	if err := json.Unmarshal(created.Body.Bytes(), &createdEntity); err != nil {
		t.Fatalf("decode create: %v; body = %s", err, created.Body.String())
	}
	id := createdEntity.ID
	if id == "" {
		t.Fatalf("create returned no id: %s", created.Body.String())
	}
	w := createdEntity.Warnings
	if len(w) != 1 || w[0].Code != "required_property_unset" || w[0].Path != "/properties/document" {
		t.Errorf("create warnings = %+v, want only required_property_unset on /properties/document", w)
	}

	body, contentType := multipartBody(t, "signed.txt", []byte("approved"))
	req := httptest.NewRequest(http.MethodPut, "/api/v1/signoffs/"+id+"/_attachments/document", body)
	req.Header.Set("Content-Type", contentType)
	upload := httptest.NewRecorder()
	uiRouter(app).ServeHTTP(upload, req)
	if upload.Code != http.StatusOK {
		t.Fatalf("upload: status = %d, want 200; body = %s", upload.Code, upload.Body.String())
	}

	got := decodeEntityResponse(t, doRequest(t, app, http.MethodGet, "/api/v1/signoffs/"+id))
	if got.Attachments == nil {
		t.Fatalf("GET has no _attachments: %+v", got)
	}
	files := (*got.Attachments)["document"]
	if len(files) != 1 || files[0].FileName != "signed.txt" {
		t.Errorf("_attachments.document = %+v, want one file signed.txt", files)
	}
	stamped := regexp.MustCompile(`^attachments/` + regexp.QuoteMeta(id) + `/document/[0-9a-f]{16}/signed\.txt$`)
	if doc, _ := got.Properties["document"].(string); !stamped.MatchString(doc) {
		t.Errorf("property document = %q, want the stamped attachment path", doc)
	}
}
