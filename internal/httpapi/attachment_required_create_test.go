package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

func decodeWireEntity(t *testing.T, rec *httptest.ResponseRecorder) v1.Entity {
	t.Helper()
	var got v1.Entity
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode entity: %v; body = %s", err, rec.Body.String())
	}
	return got
}

// TestV1CreateEntity_RequiredFileThenUpload pins the server half of the
// two-phase create with a required file property (BUG-L1DHC5, e2e
// attachments-create "a required file property"): the create without the
// file is accepted, and the upload that follows sets the property.
func TestV1CreateEntity_RequiredFileThenUpload(t *testing.T) {
	app := newRequiredFileApp(t)

	created := routeJSON(t, app, http.MethodPost, "/api/v1/signoffs", `{"properties":{"title":"Needs sign-off"}}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create without the file: status = %d, want 201; body = %s", created.Code, created.Body.String())
	}
	id := decodeWireEntity(t, created).ID
	if id == "" {
		t.Fatalf("create returned no id: %s", created.Body.String())
	}

	body, contentType := multipartBody(t, "signed.txt", []byte("approved"))
	req := httptest.NewRequest(http.MethodPut, "/api/v1/signoffs/"+id+"/_attachments/document", body)
	req.Header.Set("Content-Type", contentType)
	upload := httptest.NewRecorder()
	uiRouter(app).ServeHTTP(upload, req)
	if upload.Code != http.StatusOK {
		t.Fatalf("upload: status = %d, want 200; body = %s", upload.Code, upload.Body.String())
	}

	get := doRequest(t, app, http.MethodGet, "/api/v1/signoffs/"+id)
	if get.Code != http.StatusOK {
		t.Fatalf("GET: status = %d, body = %s", get.Code, get.Body.String())
	}
	got := decodeWireEntity(t, get)
	if got.Attachments == nil {
		t.Fatalf("GET has no _attachments: %s", get.Body.String())
	}
	files := (*got.Attachments)["document"]
	if len(files) != 1 || files[0].FileName != "signed.txt" {
		t.Errorf("_attachments.document = %+v, want one file signed.txt", files)
	}
	if doc, _ := got.Properties["document"].(string); doc == "" {
		t.Errorf("property document is unset after the upload: %s", get.Body.String())
	}
}
