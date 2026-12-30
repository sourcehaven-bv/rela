package openapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"sync"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/realtimecfg"
)

// Config holds configuration for spec generation.
type Config struct {
	Title       string // API title (defaults to "Rela API")
	Description string // API description
	Version     string // API version (defaults to "1.0.0")
	ServerURL   string // Server URL (optional; defaults to "/", the origin serving the spec)

	// AuthHeader is the request header the server reads its identity
	// assertion from, when it requires one: "Authorization" is described as
	// an HTTP bearer scheme, any other name as an API key in that header.
	// Empty means the server is unauthenticated and no scheme is emitted.
	AuthHeader string
}

// Generator builds OpenAPI specs from metamodels.
type Generator struct {
	meta *metamodel.Metamodel
	cfg  Config
	// realtime loads the realtime configuration the channel paths describe;
	// nil, or a nil result, emits no channel paths. See SetRealtime.
	realtime func() *realtimecfg.Compiled

	// Caching
	build      sync.Mutex
	mu         sync.RWMutex
	cachedSpec *Spec
	cachedJSON []byte
	cachedHash string
	// cachedRT is the realtime configuration the cached spec describes. A
	// reload publishes a new *Compiled, so a pointer compare invalidates.
	cachedRT *realtimecfg.Compiled
	// gen counts changes to meta and cfg. A spec built from an older
	// generation is returned but not cached, so a SetAuthHeader that lands
	// mid-build cannot be overwritten by the stale result.
	gen uint64
}

// New creates a new OpenAPI generator for the given metamodel.
func New(meta *metamodel.Metamodel, cfg Config) *Generator {
	if cfg.Title == "" {
		cfg.Title = "Rela API"
	}
	if cfg.Version == "" {
		cfg.Version = "1.0.0"
	}
	return &Generator{
		meta: meta,
		cfg:  cfg,
	}
}

// Generate returns the OpenAPI spec for the current model.
func (g *Generator) Generate() *Spec {
	spec, _, _ := g.buildSpec(false)
	return spec
}

// GenerateJSON returns the cached encoding of the OpenAPI spec.
func (g *Generator) GenerateJSON() ([]byte, error) {
	_, data, err := g.buildSpec(true)
	return data, err
}

type buildKey struct {
	gen  uint64
	hash string
	rt   *realtimecfg.Compiled
}

// snapshot captures the model and settings together. The loader and model
// hash run outside the lock so reloads never wait for either operation.
func (g *Generator) snapshot() (*Generator, buildKey) {
	g.mu.RLock()
	source := &Generator{meta: g.meta, cfg: g.cfg}
	load, gen := g.realtime, g.gen
	g.mu.RUnlock()
	key := buildKey{gen: gen, hash: source.computeMetamodelHash()}
	if load != nil {
		key.rt = load()
	}
	return source, key
}

func (g *Generator) cached(key buildKey) (spec *Spec, data []byte) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	if key.gen != g.gen || key.hash != g.cachedHash || key.rt != g.cachedRT {
		return nil, nil
	}
	return g.cachedSpec, g.cachedJSON
}

// buildSpec serializes only misses. Waiters reuse both the spec and its
// encoding. A reload can invalidate a build in progress without blocking it.
func (g *Generator) buildSpec(encode bool) (*Spec, []byte, error) {
	source, key := g.snapshot()
	if spec, data := g.cached(key); spec != nil && (!encode || data != nil) {
		return spec, data, nil
	}

	g.build.Lock()
	g.mu.RLock()
	stale := g.gen != key.gen
	g.mu.RUnlock()
	if stale {
		g.build.Unlock()
		source, key = g.snapshot()
		g.build.Lock()
	}
	defer g.build.Unlock()
	spec, data := g.cached(key)
	if spec == nil {
		spec = source.generate(key.rt)
	}
	if encode && data == nil {
		var err error
		data, err = json.MarshalIndent(spec, "", "  ")
		if err != nil {
			return nil, nil, err
		}
	}
	g.mu.Lock()
	if g.gen == key.gen {
		g.cachedSpec = spec
		g.cachedJSON = data
		g.cachedHash = key.hash
		g.cachedRT = key.rt
	}
	g.mu.Unlock()
	return spec, data, nil
}

// Invalidate clears the cached spec (call when metamodel changes).
func (g *Generator) Invalidate() {
	g.mu.Lock()
	g.gen++
	g.cachedSpec = nil
	g.cachedJSON = nil
	g.cachedHash = ""
	g.mu.Unlock()
}

// UpdateMetamodel updates the metamodel reference and invalidates cache.
func (g *Generator) UpdateMetamodel(meta *metamodel.Metamodel) {
	g.mu.Lock()
	g.meta = meta
	g.gen++
	g.cachedSpec = nil
	g.cachedJSON = nil
	g.cachedHash = ""
	g.mu.Unlock()
}

// SetAuthHeader sets [Config.AuthHeader] after construction, for a server
// whose identity gate is configured once the generator already exists.
func (g *Generator) SetAuthHeader(header string) {
	g.mu.Lock()
	g.cfg.AuthHeader = header
	g.gen++
	g.cachedSpec = nil
	g.cachedJSON = nil
	g.cachedHash = ""
	g.mu.Unlock()
}

// SetRealtime installs the loader of the realtime configuration. With a
// loader that returns a configuration, the spec describes the channel routes
// of each entity type a channel type attaches to. Without one it has no
// channel paths, because the server then answers every channel route 404.
// The loader is called on each Generate, so a realtime.yaml reload shows in
// the next spec.
//
// Nil: load is accepted and removes the channel paths.
func (g *Generator) SetRealtime(load func() *realtimecfg.Compiled) {
	g.mu.Lock()
	g.realtime = load
	g.gen++
	g.cachedSpec = nil
	g.cachedJSON = nil
	g.cachedHash = ""
	g.cachedRT = nil
	g.mu.Unlock()
}

// generate builds a fresh OpenAPI spec from the metamodel and rt, the
// realtime configuration (nil when realtime is off).
func (g *Generator) generate(rt *realtimecfg.Compiled) *Spec {
	cfg := g.cfg

	spec := &Spec{
		OpenAPI: "3.1.0",
		Info: Info{
			Title:       cfg.Title,
			Description: cfg.Description,
			Version:     cfg.Version,
		},
		Paths: make(map[string]PathItem),
		Components: &Components{
			Schemas: make(map[string]*Schema),
		},
	}

	// Paths are absolute (/api/v1/...), so the server is the origin. A
	// relative "/" resolves against wherever the spec was fetched from, which
	// stays right behind a proxy without trusting a forwarded Host.
	serverURL := cfg.ServerURL
	if serverURL == "" {
		serverURL = "/"
	}
	spec.Servers = []Server{{URL: serverURL}}
	addSecurity(spec, cfg.AuthHeader)

	// Add system paths (static endpoints)
	g.addSystemPaths(spec)

	// Add entity paths (dynamic from metamodel)
	entityTypes := g.meta.EntityTypes()
	slices.Sort(entityTypes) // Deterministic order
	for _, typeName := range entityTypes {
		def := g.meta.Entities[typeName]
		g.addEntityPaths(spec, typeName, def)
	}
	g.addChannelPaths(spec, rt, entityTypes)

	// Add common schemas
	g.addCommonSchemas(spec)

	if cfg.AuthHeader != "" {
		addUnauthorized(spec)
	}

	return spec
}

// computeMetamodelHash computes a hash of the metamodel for cache invalidation.
// This includes entity types, their properties, relations, and custom types.
func (g *Generator) computeMetamodelHash() string {
	h := sha256.New()

	// Hash entity types (sorted for determinism)
	entityTypes := g.meta.EntityTypes()
	slices.Sort(entityTypes)
	for _, typeName := range entityTypes {
		h.Write([]byte("entity:" + typeName))
		def := g.meta.Entities[typeName]

		// Hash entity metadata
		h.Write([]byte(def.Label))
		h.Write([]byte(def.Description))
		h.Write([]byte(def.GetPlural(typeName)))

		// Hash properties (sorted)
		propNames := make([]string, 0, len(def.Properties))
		for name := range def.Properties {
			propNames = append(propNames, name)
		}
		slices.Sort(propNames)
		for _, name := range propNames {
			prop := def.Properties[name]
			h.Write([]byte("prop:" + name))
			h.Write([]byte(prop.Type))
			if prop.Required {
				h.Write([]byte("required"))
			}
			if prop.List {
				h.Write([]byte("list"))
			}
			for _, v := range prop.Values {
				h.Write([]byte("value:" + v))
			}
		}
	}

	// Hash relation types (sorted)
	relNames := make([]string, 0, len(g.meta.Relations))
	for name := range g.meta.Relations {
		relNames = append(relNames, name)
	}
	slices.Sort(relNames)
	for _, name := range relNames {
		rel := g.meta.Relations[name]
		h.Write([]byte("relation:" + name))
		h.Write([]byte(rel.Label))
		for _, f := range rel.From {
			h.Write([]byte("from:" + f))
		}
		for _, t := range rel.To {
			h.Write([]byte("to:" + t))
		}
	}

	// Hash custom types (sorted)
	typeNames := make([]string, 0, len(g.meta.Types))
	for name := range g.meta.Types {
		typeNames = append(typeNames, name)
	}
	slices.Sort(typeNames)
	for _, name := range typeNames {
		ct := g.meta.Types[name]
		h.Write([]byte("type:" + name))
		for _, v := range ct.Values {
			h.Write([]byte("value:" + v))
		}
	}

	return hex.EncodeToString(h.Sum(nil))
}

// securitySchemeName names the one scheme addSecurity emits.
const securitySchemeName = "identity"

// addSecurity declares how a client authenticates, from [Config.AuthHeader].
func addSecurity(spec *Spec, header string) {
	if header == "" {
		return
	}
	scheme := &SecurityScheme{Type: "apiKey", In: "header", Name: header}
	if strings.EqualFold(header, "Authorization") {
		scheme = &SecurityScheme{Type: "http", Scheme: "bearer"}
	}
	scheme.Description = "The identity assertion the server verifies. Behind an " +
		"authenticating proxy, send the proxy's own credential instead."
	spec.Components.SecuritySchemes = map[string]*SecurityScheme{securitySchemeName: scheme}
	spec.Security = []SecurityRequirement{{securitySchemeName: {}}}
}

// addUnauthorized declares the 401 every operation can answer when the
// server requires an identity assertion.
func addUnauthorized(spec *Spec) {
	for _, item := range spec.Paths {
		for _, op := range []*Operation{item.Get, item.Put, item.Post, item.Patch, item.Delete} {
			if op != nil {
				op.Responses["401"] = Response{
					Description: "Missing or invalid credential",
					Content:     problemContent(),
				}
			}
		}
	}
}
