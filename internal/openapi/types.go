// Package openapi provides OpenAPI 3.1 spec generation from rela metamodels.
package openapi

import "encoding/json"

// Spec represents an OpenAPI 3.1 specification.
type Spec struct {
	OpenAPI    string              `json:"openapi"`
	Info       Info                `json:"info"`
	Servers    []Server            `json:"servers,omitempty"`
	Paths      map[string]PathItem `json:"paths"`
	Components *Components         `json:"components,omitempty"`
	// Security applies to every operation; see [SecurityRequirement].
	Security []SecurityRequirement `json:"security,omitempty"`
}

// SecurityRequirement maps a [Components.SecuritySchemes] name to the scopes
// it needs (none, for a bearer or API-key scheme).
type SecurityRequirement map[string][]string

// SecurityScheme describes how a client authenticates.
type SecurityScheme struct {
	Type        string `json:"type"`             // "http" or "apiKey"
	Scheme      string `json:"scheme,omitempty"` // "bearer", for type http
	In          string `json:"in,omitempty"`     // "header", for type apiKey
	Name        string `json:"name,omitempty"`   // the header name, for type apiKey
	Description string `json:"description,omitempty"`
}

// Info provides metadata about the API.
type Info struct {
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Version     string `json:"version"`
}

// Server represents an API server.
type Server struct {
	URL         string `json:"url"`
	Description string `json:"description,omitempty"`
}

// Components holds reusable schema and security scheme definitions.
type Components struct {
	Schemas         map[string]*Schema         `json:"schemas,omitempty"`
	SecuritySchemes map[string]*SecurityScheme `json:"securitySchemes,omitempty"`
}

// PathItem describes operations available on a single path.
type PathItem struct {
	Summary     string      `json:"summary,omitempty"`
	Description string      `json:"description,omitempty"`
	Get         *Operation  `json:"get,omitempty"`
	Put         *Operation  `json:"put,omitempty"`
	Post        *Operation  `json:"post,omitempty"`
	Patch       *Operation  `json:"patch,omitempty"`
	Delete      *Operation  `json:"delete,omitempty"`
	Parameters  []Parameter `json:"parameters,omitempty"`
}

// Operation describes a single API operation on a path.
type Operation struct {
	OperationID string              `json:"operationId,omitempty"`
	Summary     string              `json:"summary,omitempty"`
	Description string              `json:"description,omitempty"`
	Tags        []string            `json:"tags,omitempty"`
	Parameters  []Parameter         `json:"parameters,omitempty"`
	RequestBody *RequestBody        `json:"requestBody,omitempty"`
	Responses   map[string]Response `json:"responses"`
}

// Parameter describes a single operation parameter.
type Parameter struct {
	Name        string  `json:"name"`
	In          string  `json:"in"` // "path", "query", "header", "cookie"
	Description string  `json:"description,omitempty"`
	Required    bool    `json:"required,omitempty"`
	Style       string  `json:"style,omitempty"`
	Explode     bool    `json:"explode,omitempty"`
	Schema      *Schema `json:"schema,omitempty"`
}

// RequestBody describes a single request body.
type RequestBody struct {
	Description string               `json:"description,omitempty"`
	Required    bool                 `json:"required,omitempty"`
	Content     map[string]MediaType `json:"content"`
}

// Response describes a single response from an API operation.
type Response struct {
	Description string               `json:"description"`
	Content     map[string]MediaType `json:"content,omitempty"`
	Headers     map[string]Header    `json:"headers,omitempty"`
}

// MediaType provides schema and examples for a media type.
type MediaType struct {
	Schema *Schema `json:"schema,omitempty"`
	// Encoding describes the parts of a multipart body, keyed by property.
	Encoding map[string]Encoding `json:"encoding,omitempty"`
}

// Encoding describes one part of a multipart request body.
type Encoding struct {
	ContentType string `json:"contentType,omitempty"`
}

// Header describes a single header.
type Header struct {
	Description string  `json:"description,omitempty"`
	Schema      *Schema `json:"schema,omitempty"`
}

// Schema represents a JSON Schema (OpenAPI 3.1 uses JSON Schema draft 2020-12).
type Schema struct {
	// Reference to another schema
	Ref string `json:"$ref,omitempty"`

	// Type information
	Type   string   `json:"type,omitempty"`
	Format string   `json:"format,omitempty"`
	Enum   []string `json:"enum,omitempty"`

	// Object properties
	Properties           map[string]*Schema `json:"properties,omitempty"`
	Required             []string           `json:"required,omitempty"`
	AdditionalProperties *Schema            `json:"additionalProperties,omitempty"`
	// Closed marks an object that admits no property beyond Properties.
	// It renders as `additionalProperties: false` and wins over
	// AdditionalProperties.
	Closed bool `json:"-"`

	// Array items
	Items *Schema `json:"items,omitempty"`

	// Composition
	AllOf []*Schema `json:"allOf,omitempty"`
	OneOf []*Schema `json:"oneOf,omitempty"`
	AnyOf []*Schema `json:"anyOf,omitempty"`
	// Not admits what its schema refuses. `{"not": {}}` admits nothing: as
	// additionalProperties it closes an object, like JSON Schema's `false`.
	Not *Schema `json:"not,omitempty"`

	// Metadata
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Default     any    `json:"default,omitempty"`
	// ReadOnly marks a value the API serves but refuses on write.
	ReadOnly bool `json:"readOnly,omitempty"`

	// Limits are the value constraints. They render inline.
	Limits
}

// Limits are the value constraints of a [Schema]: numeric bounds, the
// length of a string and the size of an array.
type Limits struct {
	// Numeric constraints
	Minimum *float64 `json:"minimum,omitempty"`
	Maximum *float64 `json:"maximum,omitempty"`

	// String constraints
	MaxLength int `json:"maxLength,omitempty"`

	// Array constraints
	MaxItems    int  `json:"maxItems,omitempty"`
	UniqueItems bool `json:"uniqueItems,omitempty"`
}

// MarshalJSON renders s, with `additionalProperties: false` when s is
// [Schema.Closed].
func (s Schema) MarshalJSON() ([]byte, error) {
	type plain Schema
	if !s.Closed {
		return json.Marshal(plain(s))
	}
	return json.Marshal(struct {
		plain
		AdditionalProperties bool `json:"additionalProperties"`
	}{plain: plain(s)})
}

// Ref creates a schema reference to a component.
func Ref(name string) *Schema {
	return &Schema{Ref: "#/components/schemas/" + name}
}

// StringSchema returns a basic string schema.
func StringSchema() *Schema {
	return &Schema{Type: "string"}
}

// IntegerSchema returns a basic integer schema.
func IntegerSchema() *Schema {
	return &Schema{Type: "integer"}
}

// BooleanSchema returns a basic boolean schema.
func BooleanSchema() *Schema {
	return &Schema{Type: "boolean"}
}

// ArraySchema returns an array schema with the given item schema.
func ArraySchema(items *Schema) *Schema {
	return &Schema{Type: "array", Items: items}
}

// ObjectSchema returns an object schema with the given properties.
func ObjectSchema(props map[string]*Schema, required []string) *Schema {
	return &Schema{
		Type:       "object",
		Properties: props,
		Required:   required,
	}
}
