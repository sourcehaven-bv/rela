package openapi

import (
	"fmt"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// buildEntitySchema builds a JSON Schema for an entity type.
// ownerSchema describes `_owner`: the entity a row is shown as part of,
// through an owning relation (TKT-QO14GB).
func ownerSchema() *Schema {
	return &Schema{
		Type:        "object",
		Description: "The entity this one is shown as part of, through an owning relation",
		Properties: map[string]*Schema{
			"id": StringSchema(), "type": StringSchema(), "title": StringSchema(), "relation": StringSchema(),
		},
	}
}

func (g *Generator) buildEntitySchema(typeName string, def metamodel.EntityDef) *Schema {
	props := make(map[string]*Schema)
	required := []string{"id", "type"}

	// Core fields
	props["id"] = &Schema{Type: "string", Description: "Unique entity identifier"}
	props["type"] = &Schema{Type: "string", Enum: []string{typeName}, Description: "Entity type"}
	props["content"] = &Schema{Type: "string", Description: "Markdown body content"}
	props["_self"] = &Schema{Type: "string", Format: "uri-reference", Description: "Self link"}
	props["_owner"] = ownerSchema()
	props["_lease"] = leaseSchema()
	props["_title"] = &Schema{Type: "string", Description: "Display title, resolved from the type's display property"}
	props["_redacted"] = &Schema{
		Type: "array", Items: StringSchema(),
		Description: "Properties withheld from this reader; absent when nothing is withheld",
	}
	props["_updated"] = &Schema{
		Type: "string", Format: "date-time",
		Description: "When the row last changed (per-entity responses); absent when any property is withheld",
	}
	// Per-entity response metadata. Typed loosely: these are UI hints and
	// provenance whose detailed shape is documented in the API reference.
	for name, desc := range map[string]string{
		"_fields":      "Per-property write affordances for this reader",
		"_relations":   "Per-relation-type write affordances for this reader",
		"_transitions": "Outgoing state-machine transitions per property, for this reader",
		"_world":       "Which world resolved this face, and how (single-entity GET only)",
		"mentions":     "Titles of the entity IDs referenced in content (single-entity GET only)",
	} {
		props[name] = &Schema{Type: "object", Description: desc}
	}
	for name, desc := range map[string]string{
		"_copies":                "Copy definitions offered from this face (promote, translate)",
		"_conversions":           "Operator-declared entity type conversions offered from this entity",
		"_task_item_conversions": "Recipes that turn a task item in this entity's body into a linked entity",
		"_faces":                 "The other faces of this entity the reader may see",
		"inaccessible":           "Properties that exist but whose value cannot be read (locked content)",
		"warnings":               "Soft validation findings from the write that produced this response",
	} {
		props[name] = &Schema{Type: "array", Items: &Schema{Type: "object"}, Description: desc}
	}
	props["_versions"] = &Schema{
		Type:        "object",
		Description: "Version token per field, for a PATCH with preconditions",
		Properties: map[string]*Schema{
			"properties": {Type: "object", AdditionalProperties: StringSchema()},
			"content":    StringSchema(),
		},
	}
	// Sent on every per-entity response, as {} for a type without files.
	props["_attachments"] = &Schema{
		Type:                 "object",
		AdditionalProperties: ArraySchema(Ref("Attachment")),
		Description:          "Attached files by file property",
	}

	// Properties object
	props["properties"] = partialSchema(g.buildPropertiesSchema(def))

	// Relations map (relation type -> array of target IDs)
	props["relations"] = &Schema{
		Type: "object",
		AdditionalProperties: &Schema{
			Type:  "array",
			Items: StringSchema(),
		},
		Description: "Outgoing relations by type",
	}

	// Included entities map (for sideloading)
	props["included"] = &Schema{
		Type:                 "object",
		AdditionalProperties: Ref("Entity"),
		Description:          "Sideloaded related entities",
	}

	// Actions
	props["_actions"] = Ref("EntityActions")

	return &Schema{
		Type:        "object",
		Title:       def.Label,
		Description: def.Description,
		Properties:  props,
		Required:    required,
	}
}

// buildPropertiesSchema builds the properties object schema for an entity type.
func (g *Generator) buildPropertiesSchema(def metamodel.EntityDef) *Schema {
	props := make(map[string]*Schema)
	var required []string

	// Sort property names for deterministic output
	propNames := make([]string, 0, len(def.Properties))
	for name := range def.Properties {
		propNames = append(propNames, name)
	}
	slices.Sort(propNames)

	for _, name := range propNames {
		propDef := def.Properties[name]
		props[name] = g.propertyToSchema(propDef)
		if propDef.Required {
			required = append(required, name)
		}
	}

	return &Schema{
		Type:       "object",
		Properties: props,
		Required:   required,
	}
}

// propertyToSchema converts a metamodel property definition to a JSON Schema.
func (g *Generator) propertyToSchema(prop metamodel.PropertyDef) *Schema {
	var base *Schema

	switch prop.Type {
	case metamodel.PropertyTypeString:
		base = &Schema{Type: "string"}
	case metamodel.PropertyTypeDate:
		base = &Schema{Type: "string", Format: "date"}
	case metamodel.PropertyTypeDatetime:
		base = &Schema{Type: "string", Format: "date-time"}
	case metamodel.PropertyTypeInteger:
		base = &Schema{Type: "integer"}
	case metamodel.PropertyTypeDecimal:
		// Decimal text keeps the value exact; a JSON number would pass
		// through a binary float in most clients.
		base = &Schema{Type: "string", Format: "decimal", Description: "Decimal text, such as 12.50"}
	case metamodel.PropertyTypeBoolean:
		base = &Schema{Type: "boolean"}
	case metamodel.PropertyTypeFile:
		base = &Schema{Type: "string", Format: "uri-reference"}
	case metamodel.PropertyTypeExternalRef:
		base = &Schema{
			Type: "object",
			Properties: map[string]*Schema{
				"id":  {Type: "string", Description: "Id of the counterpart in system " + prop.System},
				"url": {Type: "string", Format: "uri"},
			},
			Required: []string{"id"},
			ReadOnly: true,
		}
	case metamodel.PropertyTypeRows:
		base = g.rowsSchema(prop)
	default:
		// Check if it's a custom enum type
		if ct, ok := g.meta.Types[prop.Type]; ok {
			base = &Schema{Type: "string", Enum: ct.Values}
			if ct.Default != "" {
				base.Default = ct.Default
			}
		} else {
			// Unknown type, default to string
			base = &Schema{Type: "string"}
		}
	}

	// Handle inline enum values (override custom type values)
	if len(prop.Values) > 0 {
		base.Enum = prop.Values
	}

	// Add description
	if prop.Description != "" {
		base.Description = prop.Description
	}

	// Add default
	if prop.Default != "" && base.Default == nil {
		base.Default = prop.Default
	}

	// Handle list properties (multi-select)
	if prop.List {
		return &Schema{
			Type:        "array",
			Items:       base,
			Description: base.Description,
		}
	}

	return base
}

// buildCreateEntitySchema builds the request body schema for creating an entity.
func (g *Generator) buildCreateEntitySchema(typeName string, def metamodel.EntityDef) *Schema {
	props := make(map[string]*Schema)

	// Optional ID (auto-generated if omitted)
	props["id"] = &Schema{
		Type:        "string",
		Description: "Custom entity ID (auto-generated if omitted)",
	}

	// Properties (the inner properties object already has its own Required array)
	props["properties"] = g.buildPropertiesSchema(def)

	// Content
	props["content"] = &Schema{
		Type:        "string",
		Description: "Markdown body content",
	}

	// Properties object is required at the request level
	return &Schema{
		Type:        "object",
		Title:       "Create" + typeName,
		Description: "Request body for creating a " + def.Label,
		Properties:  props,
		Required:    []string{"properties"},
	}
}

// buildUpdateEntitySchema builds the request body schema for updating an entity.
func (g *Generator) buildUpdateEntitySchema(typeName string, def metamodel.EntityDef) *Schema {
	props := make(map[string]*Schema)

	// Properties (partial update)
	props["properties"] = partialSchema(g.buildPropertiesSchema(def))

	props["properties_unset"] = &Schema{
		Type: "array", Items: StringSchema(),
		Description: "Property names to remove from the entity",
	}

	if rows := rowOpsSchema(def); rows != nil {
		props["rows"] = rows
	}

	// Content
	props["content"] = &Schema{
		Type:        "string",
		Description: "Markdown body content",
	}

	// Relations: each relation type's value is one of two shapes —
	// the legacy IDs-only array, or the JSON:API §9-shaped wrapper
	// with per-edge meta + content. See Layer 1 of TKT-6WLSW.
	props["relations"] = &Schema{
		Type: "object",
		AdditionalProperties: &Schema{
			OneOf: []*Schema{
				ArraySchema(StringSchema()),
				Ref("RelationsUpdate"),
			},
			Description: "Either a legacy array of target IDs OR a JSON:API §9 wrapper {data: [...]}",
		},
		Description: "Outgoing relations by relation type. Mixing legacy and JSON:API shapes in one body returns 400.",
	}

	return &Schema{
		Type:        "object",
		Title:       "Update" + typeName,
		Description: "Request body for updating a " + def.Label + " (PATCH - partial update). See docs/data-entry/api-reference.md for the full contract.",
		Properties:  props,
	}
}

// partialSchema returns a copy of an object schema with no required
// properties and no defaults. A PATCH names only what it changes, and a
// response may lack a required property that visible: redaction hid.
func partialSchema(full *Schema) *Schema {
	partial := *full
	partial.Required = nil
	partial.Properties = make(map[string]*Schema, len(full.Properties))
	for name, ps := range full.Properties {
		p := *ps
		p.Default = nil
		if ps.Items != nil {
			items := *ps.Items
			items.Default = nil
			p.Items = &items
		}
		partial.Properties[name] = &p
	}
	return &partial
}

// buildRelationRequestSchema builds the request body schema for creating a relation.
func (g *Generator) buildRelationRequestSchema() *Schema {
	return &Schema{
		Type:  "object",
		Title: "CreateRelation",
		Properties: map[string]*Schema{
			"id": {
				Type:        "string",
				Description: "Target entity ID",
			},
			"meta": {
				Type:                 "object",
				AdditionalProperties: StringSchema(),
				Description:          "Relation metadata properties",
			},
		},
		Required: []string{"id"},
	}
}

// addCommonSchemas adds shared schema definitions to the spec.
//
//nolint:funlen // Long function is acceptable for declarative schema definitions
func (g *Generator) addCommonSchemas(spec *Spec) {
	// Generic Entity (union type)
	spec.Components.Schemas["Entity"] = &Schema{
		Type:        "object",
		Description: "A rela entity",
		Properties: map[string]*Schema{
			"id":         {Type: "string"},
			"type":       {Type: "string"},
			"properties": {Type: "object", AdditionalProperties: &Schema{}},
			"content":    {Type: "string"},
			"relations": {
				Type:                 "object",
				AdditionalProperties: ArraySchema(StringSchema()),
			},
			"_self":    {Type: "string", Format: "uri-reference"},
			"_owner":   ownerSchema(),
			"warnings": ArraySchema(Ref("Warning")),
		},
		Required: []string{"id", "type"},
	}

	// JSON:API §9-shaped wrapper for one relation type's desired state.
	spec.Components.Schemas["RelationsUpdate"] = &Schema{
		Type: "object",
		Description: "Desired state for one relation type. " +
			"Sending data: [] removes every edge of this relation type — see the data-loss " +
			"footgun callout in docs/data-entry/api-reference.md.",
		Properties: map[string]*Schema{
			"data": ArraySchema(Ref("ResourceIdentifier")),
		},
		Required: []string{"data"},
	}

	// Per-edge resource identifier with rela's upsert convention.
	spec.Components.Schemas["ResourceIdentifier"] = &Schema{
		Type: "object",
		Properties: map[string]*Schema{
			"type":       {Type: "string", Description: "Target entity type"},
			"id":         {Type: "string", Description: "Target entity ID"},
			"meta":       {Type: "object", AdditionalProperties: &Schema{}, Description: "Per-edge meta properties (upsert)"},
			"meta_unset": ArraySchema(StringSchema()),
			"content":    {Type: "string", Description: "Per-edge body (only for relation types with content: true)"},
		},
		Required: []string{"type", "id"},
	}

	// Soft-condition warning surfaced inline in successful PATCH responses.
	// Code values match the corresponding analyze_* finding codes.
	spec.Components.Schemas["Warning"] = &Schema{
		Type: "object",
		Properties: map[string]*Schema{
			"code":   {Type: "string", Description: "Stable warning code, matching analyze_* finding codes"},
			"path":   {Type: "string", Description: "RFC 6901 JSON Pointer to the offending field"},
			"detail": {Type: "string", Description: "Human-readable explanation"},
		},
		Required: []string{"code"},
	}

	// List response wrapper
	spec.Components.Schemas["ListResponse"] = &Schema{
		Type: "object",
		Properties: map[string]*Schema{
			"data": ArraySchema(Ref("Entity")),
			"meta": Ref("ListMeta"),
		},
		Required: []string{"data", "meta"},
	}

	// List metadata
	spec.Components.Schemas["ListMeta"] = &Schema{
		Type: "object",
		Properties: map[string]*Schema{
			"total":    IntegerSchema(),
			"page":     IntegerSchema(),
			"per_page": IntegerSchema(),
			"has_more": BooleanSchema(),
		},
		Required: []string{"total", "page", "per_page", "has_more"},
	}

	// Entity actions
	spec.Components.Schemas["EntityActions"] = &Schema{
		Type: "object",
		Description: "Write affordances for this reader: verb (create, update, delete, rename) or " +
			"action:<id> to whether it is offered. A UI hint; the server re-authorizes every write.",
		AdditionalProperties: BooleanSchema(),
	}

	// Error response (RFC 7807)
	spec.Components.Schemas["Error"] = &Schema{
		Type:        "object",
		Title:       "Problem Details",
		Description: "RFC 7807 Problem Details for HTTP APIs",
		Properties: map[string]*Schema{
			"type":     {Type: "string", Format: "uri", Description: "Error type URI"},
			"title":    {Type: "string", Description: "Short human-readable summary"},
			"status":   {Type: "integer", Description: "HTTP status code"},
			"detail":   {Type: "string", Description: "Detailed explanation"},
			"instance": {Type: "string", Description: "URI reference to the specific occurrence"},
			"errors":   ArraySchema(Ref("FieldError")),
			"entity_id": {
				Type:        "string",
				Description: "On a 500 conversion_incomplete: the entity the conversion created before a later step failed",
			},
			"conflicts": {
				Type:        "object",
				Description: "On a 412: the fields whose stored version differs from the precondition",
			},
			"versions": {
				Type:        "object",
				Description: "On a 412: the current version token of every visible field",
			},
			"faces": {
				Type: "array", Items: StringSchema(),
				Description: "On a face_required refusal: the addresses (ID@face) to retry with",
			},
		},
		Required: []string{"type", "title", "status"},
	}

	// Attached file, as listed in an entity's _attachments
	spec.Components.Schemas["Attachment"] = &Schema{
		Type: "object",
		Properties: map[string]*Schema{
			"id":          StringSchema(),
			"filename":    StringSchema(),
			"size":        {Type: "integer", Description: "Size in bytes"},
			"contentType": StringSchema(),
			"href":        {Type: "string", Format: "uri-reference", Description: "Download link"},
		},
		Required: []string{"id", "filename", "size", "contentType", "href"},
	}

	// Field error for validation errors
	spec.Components.Schemas["FieldError"] = &Schema{
		Type: "object",
		Properties: map[string]*Schema{
			"source": {
				Type: "object",
				Properties: map[string]*Schema{
					"pointer": StringSchema(),
				},
			},
			"code":   StringSchema(),
			"detail": StringSchema(),
		},
	}

	// Schema response
	spec.Components.Schemas["Schema"] = &Schema{
		Type: "object",
		Properties: map[string]*Schema{
			"entities":  {Type: "object", AdditionalProperties: Ref("EntityType")},
			"relations": {Type: "object", AdditionalProperties: Ref("RelationType")},
			"types":     {Type: "object", AdditionalProperties: Ref("CustomType")},
		},
	}

	spec.Components.Schemas["EntityType"] = &Schema{
		Type: "object",
		Properties: map[string]*Schema{
			"label":        StringSchema(),
			"label_plural": StringSchema(),
			"plural":       StringSchema(),
			"description":  StringSchema(),
			"notice":       StringSchema(),
			"primary":      StringSchema(),
			"id_type":      StringSchema(),
			"id_prefix":    StringSchema(),
			"properties":   {Type: "object", AdditionalProperties: Ref("PropertyDef")},
		},
	}

	spec.Components.Schemas["PropertyDef"] = &Schema{
		Type: "object",
		Properties: map[string]*Schema{
			"type":        StringSchema(),
			"required":    BooleanSchema(),
			"default":     StringSchema(),
			"values":      ArraySchema(StringSchema()),
			"labels":      {Type: "object", AdditionalProperties: StringSchema()},
			"description": StringSchema(),
			"list":        BooleanSchema(),
		},
	}

	spec.Components.Schemas["RelationType"] = &Schema{
		Type: "object",
		Properties: map[string]*Schema{
			"label":        StringSchema(),
			"description":  StringSchema(),
			"from":         ArraySchema(StringSchema()),
			"to":           ArraySchema(StringSchema()),
			"owning":       BooleanSchema(),
			"within":       StringSchema(),
			"on_change":    {Type: "string", Enum: []string{"clear", "reject"}},
			"scope_owners": {Type: "object", AdditionalProperties: StringSchema()},
			"min_outgoing": IntegerSchema(),
			"max_outgoing": IntegerSchema(),
			"min_incoming": IntegerSchema(),
			"max_incoming": IntegerSchema(),
		},
	}

	spec.Components.Schemas["CustomType"] = &Schema{
		Type: "object",
		Properties: map[string]*Schema{
			"values":  ArraySchema(StringSchema()),
			"labels":  {Type: "object", AdditionalProperties: StringSchema()},
			"default": StringSchema(),
		},
	}

	// Config response
	spec.Components.Schemas["Config"] = &Schema{
		Type:        "object",
		Description: "UI configuration",
		Properties: map[string]*Schema{
			"app":        {Type: "object"},
			"forms":      {Type: "object"},
			"lists":      {Type: "object"},
			"views":      {Type: "object"},
			"kanbans":    {Type: "object"},
			"calendars":  {Type: "object"},
			"gantts":     {Type: "object"},
			"dashboard":  {Type: "object"},
			"dashboards": {Type: "object"},
			"navigation": {Type: "array"},
			"documents":  {Type: "object"},
		},
	}

	// Search response
	spec.Components.Schemas["SearchResponse"] = Ref("ListResponse")

	// Analysis response
	spec.Components.Schemas["AnalysisResult"] = &Schema{
		Type: "object",
		Properties: map[string]*Schema{
			"errors":   IntegerSchema(),
			"warnings": IntegerSchema(),
			"issues":   ArraySchema(Ref("AnalysisIssue")),
			"by_check": {Type: "object", AdditionalProperties: IntegerSchema()},
		},
	}

	spec.Components.Schemas["AnalysisIssue"] = &Schema{
		Type: "object",
		Properties: map[string]*Schema{
			"entity_id":   StringSchema(),
			"entity_type": StringSchema(),
			"message":     StringSchema(),
			"severity":    StringSchema(),
			"check_type":  StringSchema(),
		},
	}

	// Create relation request
	spec.Components.Schemas["CreateRelationRequest"] = g.buildRelationRequestSchema()
}

// rowsSchema is the array of objects a rows property holds (TKT-0VGEGH3).
func (g *Generator) rowsSchema(prop metamodel.PropertyDef) *Schema {
	row := &Schema{Type: "object", Properties: map[string]*Schema{}}
	if prop.Rows == nil {
		return &Schema{Type: "array", Items: row}
	}
	row.Properties[metamodel.RowKeyField] = &Schema{Type: "string",
		Description: "Stable row key: 1 to 64 of A-Z, a-z, 0-9, - and _; assigned when absent"}
	for _, name := range prop.Rows.FieldNames() {
		fd := prop.Rows.Fields[name]
		row.Properties[name] = g.propertyToSchema(fd)
		if fd.Required {
			row.Required = append(row.Required, name)
		}
	}
	return &Schema{Type: "array", Items: row,
		Description: fmt.Sprintf("At most %d rows", prop.Rows.Max)}
}

// rowOpsSchema describes the `rows` member of an update: row operations per
// rows property (TKT-U0M2FS1). It is nil when the type has no rows property.
func rowOpsSchema(def metamodel.EntityDef) *Schema {
	op := &Schema{
		Type: "object",
		Properties: map[string]*Schema{
			"op":     {Type: "string", Enum: []string{"insert", "update", "remove"}},
			"key":    {Type: "string"},
			"before": {Type: "string", Description: "insert: the key of the row to insert before"},
			"values": {Type: "object", Description: "insert/update: cell values; null clears a cell; never names key"},
		},
		Required: []string{"op"},
	}
	out := &Schema{Type: "object", Properties: map[string]*Schema{},
		Description: "Row operations per rows property, applied in order to the stored value"}
	for name, pd := range def.Properties {
		if pd.Type == metamodel.PropertyTypeRows {
			out.Properties[name] = ArraySchema(op)
		}
	}
	if len(out.Properties) == 0 {
		return nil
	}
	return out
}
