package openapi

import (
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

func clientGenSpec() *Spec {
	meta := &metamodel.Metamodel{
		Entities: map[string]metamodel.EntityDef{
			"ticket": {
				Label: "Ticket", LabelPlural: "Tickets",
				Properties: map[string]metamodel.PropertyDef{
					"title":  {Type: "string", Required: true},
					"status": {Type: "ticket-status"},
					"labels": {Type: "ticket-status", List: true},
				},
			},
		},
		Types: map[string]metamodel.CustomType{
			"ticket-status": {Values: []string{"open", "done"}, Default: "open"},
		},
	}
	return New(meta, Config{Title: "Test API", Version: "1.0.0"}).Generate()
}

func TestGenerator_PatchBodyIsPartial(t *testing.T) {
	spec := clientGenSpec()
	patch := spec.Paths["/api/v1/tickets/{id}"].Patch
	props := patch.RequestBody.Content["application/json"].Schema.Properties["properties"]
	if len(props.Required) != 0 {
		t.Errorf("PATCH properties required = %v, want none", props.Required)
	}
	if d := props.Properties["status"].Default; d != nil {
		t.Errorf("PATCH status default = %v, want none", d)
	}
	if d := props.Properties["labels"].Items.Default; d != nil {
		t.Errorf("PATCH labels item default = %v, want none", d)
	}
	body := patch.RequestBody.Content["application/json"].Schema
	if body.Properties["properties_unset"] == nil {
		t.Error("PATCH body does not declare properties_unset")
	}
	got := spec.Paths["/api/v1/tickets/{id}"].Get.Responses["200"].Content["application/json"].Schema
	if r := got.Properties["properties"].Required; len(r) != 0 {
		t.Errorf("response properties required = %v, want none (redaction may hide them)", r)
	}
	post := spec.Paths["/api/v1/tickets"].Post
	created := post.RequestBody.Content["application/json"].Schema.Properties["properties"]
	if len(created.Required) != 1 || created.Required[0] != "title" {
		t.Errorf("POST properties required = %v, want [title]", created.Required)
	}
	if created.Properties["status"].Default == nil {
		t.Error("POST status default was cleared")
	}
}

func TestGenerator_ListFilterIsDeepObject(t *testing.T) {
	list := clientGenSpec().Paths["/api/v1/tickets"].Get
	var filter *Parameter
	for i := range list.Parameters {
		if list.Parameters[i].Name == "filter" {
			filter = &list.Parameters[i]
		}
		if list.Parameters[i].Name == "filter[property]" {
			t.Error("placeholder parameter filter[property] is still declared")
		}
	}
	if _, ok := list.Responses["400"]; !ok {
		t.Error("list declares no 400 response")
	}
	if filter == nil {
		t.Fatal("no filter parameter")
	}
	if filter.Style != "deepObject" || !filter.Explode || filter.Schema.Type != "object" {
		t.Errorf("filter = %+v, want an exploded deepObject object", filter)
	}
}
