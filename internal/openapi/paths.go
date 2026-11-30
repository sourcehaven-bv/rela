package openapi

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// addSystemPaths adds the static system endpoint paths.
func (g *Generator) addSystemPaths(spec *Spec) {
	g.addConversionPaths(spec)
	g.addTaskItemConversionPaths(spec)
	// GET /api/v1/_openapi.json
	spec.Paths["/api/v1/_openapi.json"] = PathItem{
		Get: &Operation{
			OperationID: "getOpenAPISpec",
			Summary:     "Get OpenAPI specification",
			Description: "Returns this OpenAPI 3.1 specification",
			Tags:        []string{"System"},
			Responses: map[string]Response{
				"200": {
					Description: "OpenAPI specification",
					Content: map[string]MediaType{
						"application/json": {Schema: &Schema{Type: "object"}},
					},
				},
			},
		},
	}

	g.addLeaseRoutes(spec)
	g.addBatchRoute(spec)
	g.addReconcileRoute(spec)
	addChannelSchemaPath(spec)

	// The SSE stream, the git routes and the remote-sync routes
	// (/api/v1/_remotes) are left out: they are browser surfaces outside the
	// non-browser CSRF exemption, so a generic client would get 403
	// origin_missing from every call.
}

func (g *Generator) addConversionPaths(spec *Spec) {
	stringList := &Schema{Type: "array", Items: StringSchema()}
	body := &RequestBody{
		Required:    true,
		Description: "Source entity and values for required target fields",
		Content: jsonContent(&Schema{Type: "object", Required: []string{"source_id"}, Properties: map[string]*Schema{
			"source_id":      StringSchema(),
			"source_face":    StringSchema(),
			"target_id":      StringSchema(),
			"properties":     {Type: "object", AdditionalProperties: &Schema{}},
			"content":        StringSchema(),
			"drop_relations": stringList,
			"faces":          {Type: "object", AdditionalProperties: StringSchema()},
		}}),
	}
	result := &Schema{Type: "object", Properties: map[string]*Schema{
		"definition":        StringSchema(),
		"old_id":            StringSchema(),
		"entity_id":         StringSchema(),
		"face":              StringSchema(),
		"relations_dropped": {Type: "integer"},
	}}
	move := &Schema{Type: "object", Properties: map[string]*Schema{
		"source_face": StringSchema(),
		"target_face": StringSchema(),
	}}
	preview := &Schema{Type: "object", Properties: map[string]*Schema{
		"target_type":       StringSchema(),
		"required":          stringList,
		"required_faces":    stringList,
		"relations_to_drop": stringList,
		"invalid_relations": stringList,
		"target_faces":      stringList,
		"invalid_faces":     stringList,
		"moves":             {Type: "array", Items: move},
	}}
	refusals := map[string]Response{
		"403": {Description: "Conversion is not permitted", Content: problemContent()},
		"404": {Description: "Source entity not found", Content: problemContent()},
		"409": {Description: "Conversion definition changed, or the target id is taken", Content: problemContent()},
		"422": {Description: "Mapping or target validation failed", Content: problemContent()},
	}
	withOK := func(desc string, s *Schema) map[string]Response {
		out := map[string]Response{"200": {Description: desc, Content: jsonContent(s)}}
		maps.Copy(out, refusals)
		return out
	}
	for name := range g.meta.Conversions {
		path := "/api/v1/_conversions/" + name
		spec.Paths[path] = PathItem{Post: &Operation{
			OperationID: "convert" + capitalize(name), Summary: "Convert entity using " + name,
			Tags: []string{"Entity conversions"}, RequestBody: body,
			Responses: withOK("Converted entity identity", result),
		}}
		spec.Paths[path+"/preflight"] = PathItem{Post: &Operation{
			OperationID: "preflight" + capitalize(name), Summary: "Preview " + name,
			Tags: []string{"Entity conversions"}, RequestBody: body,
			Responses: withOK("Required fields and relationship consequences", preview),
		}}
	}
}

func (g *Generator) addTaskItemConversionPaths(spec *Spec) {
	body := &RequestBody{
		Required:    true,
		Description: "Source entity, the task item's text, and values for required target fields",
		Content: jsonContent(&Schema{Type: "object", Required: []string{"source_id", "text"}, Properties: map[string]*Schema{
			"source_id":   StringSchema(),
			"source_face": StringSchema(),
			"text":        StringSchema(),
			"properties":  {Type: "object", AdditionalProperties: &Schema{}},
		}}),
	}
	result := &Schema{Type: "object", Properties: map[string]*Schema{
		"definition":  StringSchema(),
		"entity_id":   StringSchema(),
		"entity_type": StringSchema(),
		"face":        StringSchema(),
		"title":       StringSchema(),
		"item":        {Type: "string", Enum: []string{metamodel.TaskItemLink, metamodel.TaskItemRemove}},
	}}
	preview := &Schema{Type: "object", Properties: map[string]*Schema{
		"target_type": StringSchema(),
		"required":    {Type: "array", Items: StringSchema()},
	}}
	refusals := map[string]Response{
		"403": {Description: "Conversion is not permitted", Content: problemContent()},
		"404": {Description: "Source entity not found", Content: problemContent()},
		"409": {Description: "Definition changed, or the source changed during the conversion", Content: problemContent()},
		"422": {Description: "Item text or target validation failed", Content: problemContent()},
	}
	convertRefusals := maps.Clone(refusals)
	convertRefusals["500"] = Response{
		Description: "The entity was created but its relation was not (conversion_incomplete names it in entity_id)",
		Content:     problemContent(),
	}
	withOK := func(desc string, s *Schema, refusals map[string]Response) map[string]Response {
		out := map[string]Response{"200": {Description: desc, Content: jsonContent(s)}}
		maps.Copy(out, refusals)
		return out
	}
	for name := range g.meta.TaskItemConversions {
		path := "/api/v1/_task_item_conversions/" + name
		spec.Paths[path] = PathItem{Post: &Operation{
			OperationID: "convertTaskItem" + capitalize(name), Summary: "Convert a task item using " + name,
			Tags: []string{"Task item conversions"}, RequestBody: body,
			Responses: withOK("Created entity identity", result, convertRefusals),
		}}
		spec.Paths[path+"/preflight"] = PathItem{Post: &Operation{
			OperationID: "preflightTaskItem" + capitalize(name), Summary: "Preview " + name,
			Tags: []string{"Task item conversions"}, RequestBody: body,
			Responses: withOK("Required fields the recipe leaves empty", preview, refusals),
		}}
	}
}

// addEntityPaths adds CRUD paths for an entity type.
//
//nolint:funlen // Long function is acceptable for declarative spec building
func (g *Generator) addEntityPaths(spec *Spec, typeName string, def metamodel.EntityDef) {
	plural := def.GetPlural(typeName)
	tag := def.Label
	basePath := "/api/v1/" + plural

	// Collection path: GET (list) and POST (create)
	spec.Paths[basePath] = PathItem{
		Summary: fmt.Sprintf("Collection of %s entities", def.Label),
		Get: &Operation{
			OperationID: "list" + capitalize(plural),
			Summary:     "List " + def.GetLabelPlural(),
			Description: def.Description,
			Tags:        []string{tag},
			Parameters:  g.listParameters(),
			Responses: map[string]Response{
				"200": {
					Description: "List of " + def.GetLabelPlural(),
					Content:     jsonContent(Ref("ListResponse")),
					Headers: map[string]Header{
						"X-Total-Count": {Description: "Total number of entities", Schema: IntegerSchema()},
						"X-Page":        {Description: "Current page number", Schema: IntegerSchema()},
						"X-Per-Page":    {Description: "Items per page", Schema: IntegerSchema()},
						"Link":          {Description: "Pagination links (RFC 5988)", Schema: StringSchema()},
					},
				},
				"400": {Description: "Invalid page, sort or filter", Content: problemContent()},
			},
		},
		Post: &Operation{
			OperationID: "create" + capitalize(typeName),
			Summary:     "Create a " + def.Label,
			Tags:        []string{tag},
			RequestBody: &RequestBody{
				Required: true,
				Content:  jsonContent(g.buildCreateEntitySchema(typeName, def)),
			},
			Responses: map[string]Response{
				"201": {
					Description: def.Label + " created",
					Content:     jsonContent(g.buildEntitySchema(typeName, def)),
					Headers: map[string]Header{
						"Location": {Description: "URL of created entity", Schema: StringSchema()},
					},
				},
				"422": {Description: "Validation failed", Content: problemContent()},
			},
		},
	}

	// Single entity path: GET, PATCH, DELETE
	entityPath := basePath + "/{id}"
	spec.Paths[entityPath] = PathItem{
		Summary: fmt.Sprintf("Single %s entity", def.Label),
		Parameters: []Parameter{
			{Name: "id", In: "path", Required: true, Description: "Entity ID", Schema: StringSchema()},
		},
		Get: &Operation{
			OperationID: "get" + capitalize(typeName),
			Summary:     "Get a " + def.Label,
			Tags:        []string{tag},
			Parameters: []Parameter{
				{Name: "include", In: "query", Description: "Comma-separated relation types to include", Schema: StringSchema()},
			},
			Responses: map[string]Response{
				"200": {
					Description: def.Label + " details",
					Content:     jsonContent(g.buildEntitySchema(typeName, def)),
					Headers: map[string]Header{
						"ETag": {Description: "Entity version tag", Schema: StringSchema()},
					},
				},
				"304": {Description: "Not modified (ETag match)"},
				"404": {Description: "Entity not found", Content: problemContent()},
			},
		},
		Patch: &Operation{
			OperationID: "update" + capitalize(typeName),
			Summary:     "Update a " + def.Label,
			Tags:        []string{tag},
			Parameters: []Parameter{
				{Name: "If-Match", In: "header", Description: "ETag for optimistic locking", Schema: StringSchema()},
			},
			RequestBody: &RequestBody{
				Required: true,
				Content:  jsonContent(g.buildUpdateEntitySchema(typeName, def)),
			},
			Responses: map[string]Response{
				"200": {
					Description: def.Label + " updated",
					Content:     jsonContent(g.buildEntitySchema(typeName, def)),
					Headers: map[string]Header{
						"ETag": {Description: "New entity version tag", Schema: StringSchema()},
					},
				},
				"404": {Description: "Entity not found", Content: problemContent()},
				"412": {Description: "Precondition failed (ETag mismatch)", Content: problemContent()},
				"422": {Description: "Validation failed", Content: problemContent()},
			},
		},
		Delete: &Operation{
			OperationID: "delete" + capitalize(typeName),
			Summary:     "Delete a " + def.Label,
			Tags:        []string{tag},
			Parameters: []Parameter{
				{Name: "If-Match", In: "header", Description: "ETag for optimistic locking", Schema: StringSchema()},
			},
			Responses: map[string]Response{
				"204": {Description: "Entity deleted"},
				"404": {Description: "Entity not found", Content: problemContent()},
				"412": {Description: "Precondition failed (ETag mismatch)", Content: problemContent()},
				"409": {
					Description: "Cannot delete: the entity has incoming relations, a channel whose type sets " +
						"on_entity_delete: block is attached (code channel_blocks_delete), or the entity changed " +
						"during the delete (code conflict; retry)",
					Content: problemContent(),
				},
			},
		},
	}

	// Relations path
	relationsPath := basePath + "/{id}/relations"
	spec.Paths[relationsPath] = PathItem{
		Summary: "Relations for a " + def.Label,
		Parameters: []Parameter{
			{Name: "id", In: "path", Required: true, Description: "Entity ID", Schema: StringSchema()},
		},
		Get: &Operation{
			OperationID: fmt.Sprintf("get%sRelations", capitalize(typeName)),
			Summary:     "Get all relations for a " + def.Label,
			Tags:        []string{tag},
			Responses: map[string]Response{
				"200": {
					Description: "Relations grouped by type",
					Content: jsonContent(&Schema{
						Type:                 "object",
						AdditionalProperties: ArraySchema(&Schema{Type: "object"}),
					}),
				},
				"404": {Description: "Entity not found", Content: problemContent()},
			},
		},
	}

	// Backlinks: the entities whose body mentions this one (TKT-Q6AKUN).
	spec.Paths[basePath+"/{id}/mentioned-by"] = PathItem{
		Parameters: []Parameter{
			{Name: "id", In: "path", Required: true, Description: "Entity ID", Schema: StringSchema()},
		},
		Get: &Operation{
			OperationID: fmt.Sprintf("get%sMentionedBy", capitalize(typeName)),
			Summary:     "List the entities whose body mentions a " + def.Label,
			Tags:        []string{tag},
			Parameters: []Parameter{
				{Name: "limit", In: "query", Description: "Page size, 1 to 200 (default 50)", Schema: IntegerSchema()},
				{Name: "cursor", In: "query", Description: "next_cursor from the previous page", Schema: StringSchema()},
			},
			Responses: map[string]Response{
				"200": {
					Description: "One page of mentioning entities, in id order",
					Content: jsonContent(&Schema{
						Type: "object",
						Properties: map[string]*Schema{
							"items": ArraySchema(&Schema{
								Type: "object",
								Properties: map[string]*Schema{
									"id":    StringSchema(),
									"face":  StringSchema(),
									"type":  StringSchema(),
									"title": StringSchema(),
								},
							}),
							"next_cursor": StringSchema(),
							"truncated":   BooleanSchema(),
						},
					}),
				},
				"400": {Description: "Invalid limit or cursor", Content: jsonContent(Ref("Error"))},
				"404": {Description: "Entity not found", Content: jsonContent(Ref("Error"))},
			},
		},
	}

	// Add relation type paths for valid outgoing relations
	g.addRelationTypePaths(spec, typeName, def, basePath)

	g.addAttachmentPaths(spec, typeName, def, basePath)
	g.addLeasePath(spec, typeName, def, basePath)
	g.addPresencePath(spec, typeName, def, basePath)

	// Clone action
	clonePath := basePath + "/{id}/_actions/clone"
	spec.Paths[clonePath] = PathItem{
		Parameters: []Parameter{
			{Name: "id", In: "path", Required: true, Description: "Entity ID", Schema: StringSchema()},
		},
		Post: &Operation{
			OperationID: "clone" + capitalize(typeName),
			Summary:     "Clone a " + def.Label,
			Description: "Creates a copy of the entity with a new ID",
			Tags:        []string{tag},
			Responses: map[string]Response{
				"201": {
					Description: "Cloned " + def.Label,
					Content:     jsonContent(g.buildEntitySchema(typeName, def)),
					Headers: map[string]Header{
						"Location": {Description: "URL of cloned entity", Schema: StringSchema()},
					},
				},
				"404": {Description: "Entity not found", Content: problemContent()},
			},
		},
	}
}

// addRelationTypePaths adds paths for specific relation types valid for an entity.
func (g *Generator) addRelationTypePaths(spec *Spec, typeName string, def metamodel.EntityDef, basePath string) {
	// Find all relations where this entity type can be the source
	validRelations := make(map[string]metamodel.RelationDef)
	for relName, relDef := range g.meta.Relations {
		if slices.Contains(relDef.From, typeName) {
			validRelations[relName] = relDef
		}
	}

	// Sort for deterministic output
	relNames := make([]string, 0, len(validRelations))
	for name := range validRelations {
		relNames = append(relNames, name)
	}
	slices.Sort(relNames)

	for _, relName := range relNames {
		relDef := validRelations[relName]
		relPath := fmt.Sprintf("%s/{id}/relations/%s", basePath, relName)

		// Build description from metamodel + target constraint
		pathDesc := relDef.Description
		targetConstraint := "Target must be one of: " + strings.Join(relDef.To, ", ")
		if pathDesc == "" {
			pathDesc = targetConstraint
		} else {
			pathDesc = pathDesc + ". " + targetConstraint
		}

		spec.Paths[relPath] = PathItem{
			Summary:     fmt.Sprintf("%s relations for %s", relDef.Label, def.Label),
			Description: relDef.Description,
			Parameters: []Parameter{
				{Name: "id", In: "path", Required: true, Description: "Source entity ID", Schema: StringSchema()},
			},
			Get: &Operation{
				OperationID: fmt.Sprintf("get%s%sRelations", capitalize(typeName), capitalize(relName)),
				Summary:     fmt.Sprintf("List %s relations", relDef.Label),
				Description: relDef.Description,
				Tags:        []string{def.Label, "Relations"},
				Responses: map[string]Response{
					"200": {
						Description: "List of related entity IDs",
						Content: jsonContent(ArraySchema(&Schema{
							Type: "object",
							Properties: map[string]*Schema{
								"id":   StringSchema(),
								"meta": {Type: "object"},
							},
						})),
					},
					"404": {Description: "Entity not found", Content: problemContent()},
				},
			},
			Post: &Operation{
				OperationID: fmt.Sprintf("create%s%sRelation", capitalize(typeName), capitalize(relName)),
				Summary:     fmt.Sprintf("Create %s relation", relDef.Label),
				Description: pathDesc,
				Tags:        []string{def.Label, "Relations"},
				RequestBody: &RequestBody{
					Required: true,
					Content:  jsonContent(Ref("CreateRelationRequest")),
				},
				Responses: map[string]Response{
					"201": {Description: "Relation created"},
					"404": {Description: "Source or target entity not found", Content: problemContent()},
					"422": {Description: "Invalid relation", Content: problemContent()},
				},
			},
		}

		// Delete specific relation
		deleteRelPath := relPath + "/{targetId}"
		spec.Paths[deleteRelPath] = PathItem{
			Parameters: []Parameter{
				{Name: "id", In: "path", Required: true, Description: "Source entity ID", Schema: StringSchema()},
				{Name: "targetId", In: "path", Required: true, Description: "Target entity ID", Schema: StringSchema()},
			},
			Get:   relationGetOperation(typeName, relName, relDef.Label),
			Patch: relationPatchOperation(typeName, relName, relDef.Label),
			Delete: &Operation{
				OperationID: fmt.Sprintf("delete%s%sRelation", capitalize(typeName), capitalize(relName)),
				Summary:     fmt.Sprintf("Delete %s relation", relDef.Label),
				Tags:        []string{def.Label, "Relations"},
				Parameters: []Parameter{
					{Name: "If-Match", In: "header", Description: "Relation ETag for optimistic locking", Schema: StringSchema()},
				},
				Responses: map[string]Response{
					"204": {Description: "Relation deleted"},
					"404": {Description: "Relation not found", Content: problemContent()},
					"412": {Description: "Precondition failed (ETag mismatch)", Content: problemContent()},
				},
			},
		}
	}
}

// relationReadSchema is the body of a single-relation GET.
func relationReadSchema() *Schema {
	return &Schema{
		Type: "object",
		Properties: map[string]*Schema{
			"from": StringSchema(), "type": StringSchema(), "to": StringSchema(),
			"meta":    {Type: "object"},
			"content": StringSchema(),
			"_redacted": {
				Type: "array", Items: StringSchema(),
				Description: "Meta keys withheld from this reader",
			},
			"_updated": {
				Type: "string", Format: "date-time",
				Description: "When the relation last changed; absent when the reader could be denied any meta key",
			},
		},
	}
}

// relationGetOperation reads one relation with its ETag.
func relationGetOperation(typeName, relName, label string) *Operation {
	return &Operation{
		OperationID: fmt.Sprintf("get%s%sRelation", capitalize(typeName), capitalize(relName)),
		Summary:     fmt.Sprintf("Get one %s relation", label),
		Tags:        []string{"Relations"},
		Responses: map[string]Response{
			"200": {
				Description: "The relation as this reader sees it",
				Content:     jsonContent(relationReadSchema()),
				Headers: map[string]Header{
					"ETag": {Description: "Relation version tag", Schema: StringSchema()},
				},
			},
			"304": {Description: "Not modified (If-None-Match)"},
			"404": {Description: "Relation not found", Content: problemContent()},
		},
	}
}

// relationPatchOperation updates one relation's meta, optionally guarded by
// If-Match.
func relationPatchOperation(typeName, relName, label string) *Operation {
	return &Operation{
		OperationID: fmt.Sprintf("update%s%sRelation", capitalize(typeName), capitalize(relName)),
		Summary:     fmt.Sprintf("Update one %s relation", label),
		Tags:        []string{"Relations"},
		Parameters: []Parameter{
			{Name: "If-Match", In: "header", Description: "Relation ETag for optimistic locking", Schema: StringSchema()},
		},
		RequestBody: &RequestBody{
			Required: true,
			Content: jsonContent(&Schema{
				Type: "object",
				Properties: map[string]*Schema{
					"meta":      {Type: "object"},
					"direction": StringSchema(),
					"position":  {Type: "object"},
				},
			}),
		},
		Responses: map[string]Response{
			"200": {
				Description: "Relation updated",
				Content: jsonContent(&Schema{
					Type: "object",
					Properties: map[string]*Schema{
						"from": StringSchema(), "type": StringSchema(), "to": StringSchema(),
						"meta": {Type: "object"},
					},
				}),
				Headers: map[string]Header{
					"ETag": {Description: "New relation version tag", Schema: StringSchema()},
				},
			},
			"400": {Description: "Malformed body or invalid position (order_value_invalid)", Content: problemContent()},
			"403": {Description: "Not allowed", Content: problemContent()},
			"404": {Description: "Relation not found", Content: problemContent()},
			"412": {Description: "Precondition failed (ETag mismatch)", Content: problemContent()},
		},
	}
}

// listParameters returns common query parameters for list endpoints.
func (g *Generator) listParameters() []Parameter {
	return []Parameter{
		{Name: "page", In: "query", Description: "Page number (default: 1)", Schema: IntegerSchema()},
		{Name: "per_page", In: "query", Description: "Items per page (default: 25, max: 100)", Schema: IntegerSchema()},
		{Name: "sort", In: "query", Description: "Sort fields (comma-separated, prefix with - for descending)", Schema: StringSchema()},
		filterParam,
		{Name: "include_content", In: "query", Description: "Include each row's markdown body (default: false; collection rows are content-free)", Schema: BooleanSchema()},
		relationContextParam, directionContextParam,
	}
}

// filterParam is the `filter[property]=value` family as one deepObject
// parameter, so a generated client takes `filter: {status: "open"}`. The
// operator form `filter[property][operator]` is described, not typed.
var filterParam = Parameter{
	Name: "filter", In: "query", Style: "deepObject", Explode: true,
	Description: "Filter by property value: filter[status]=active. " +
		"With an operator (eq, ne, contains, in): filter[status][ne]=done",
	Schema: &Schema{Type: "object", AdditionalProperties: StringSchema()},
}

// relationContextParam and directionContextParam are the relation context of
// a collection read: with both, every row carries `linkable`.
var (
	relationContextParam = Parameter{
		Name: "relation", In: "query", Schema: StringSchema(),
		Description: "Canonical relation type; with direction=incoming, each row carries " +
			"`linkable`: whether the caller may create that relation from the row's face",
	}
	directionContextParam = Parameter{
		Name: "direction", In: "query", Schema: StringSchema(),
		Description: "Required with relation; only `incoming` is accepted",
	}
)

// problemContent is the body of an error response from a handler: RFC 7807
// problem details, served as application/problem+json. (A refusal by the
// same-origin middleware, before any handler, is plain JSON.)
func problemContent() map[string]MediaType {
	return map[string]MediaType{
		"application/problem+json": {Schema: Ref("Error")},
	}
}

// jsonContent creates a JSON media type map with the given schema.
func jsonContent(schema *Schema) map[string]MediaType {
	return map[string]MediaType{
		"application/json": {Schema: schema},
	}
}

// capitalize returns the string with the first letter uppercased.
func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
