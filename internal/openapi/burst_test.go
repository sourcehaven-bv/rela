package openapi

import (
	"fmt"
	"sync"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/realtimecfg"
)

func TestConcurrentColdJSONBurst(t *testing.T) {
	meta := &metamodel.Metamodel{Entities: map[string]metamodel.EntityDef{}}
	for i := range 24 {
		name := fmt.Sprintf("item%d", i)
		meta.Entities[name] = metamodel.EntityDef{Label: name, LabelPlural: name + "s", Properties: map[string]metamodel.PropertyDef{"title": {Type: "string"}}}
	}
	g := New(meta, Config{})
	const callers = 7
	start := make(chan struct{})
	type answer struct {
		data []byte
		err  error
	}
	results := make(chan answer, callers)
	for range callers {
		go func() {
			<-start
			data, err := g.GenerateJSON()
			results <- answer{data, err}
		}()
	}
	close(start)
	buffers := map[*byte]bool{}
	for range callers {
		a := <-results
		if a.err != nil || len(a.data) == 0 {
			t.Fatalf("generation failed: %v", a.err)
		}
		buffers[&a.data[0]] = true
	}
	if len(buffers) != 1 {
		t.Errorf("%d distinct JSON buffers from %d simultaneous cold calls", len(buffers), callers)
	}
}

func TestConcurrentInvalidateDuringGeneration(t *testing.T) {
	g := New(&metamodel.Metamodel{}, Config{})
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	calls := 0
	g.SetRealtime(func() *realtimecfg.Compiled {
		calls++
		once.Do(func() { close(entered); <-release })
		return nil
	})
	done := make(chan *Spec, 1)
	go func() { done <- g.Generate() }()
	<-entered
	g.Invalidate()
	close(release)
	fresh := <-done
	if calls != 2 || fresh != g.Generate() {
		t.Fatal("expected a fresh snapshot after invalidation and a reusable result")
	}
}

func TestConcurrentGenerateDuringModelReload(t *testing.T) {
	g := New(&metamodel.Metamodel{}, Config{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for range 20 {
			g.UpdateMetamodel(&metamodel.Metamodel{})
			g.SetAuthHeader("Authorization")
		}
	})
	for range 20 {
		g.Generate()
	}
	wg.Wait()
	if g.Generate().Components.SecuritySchemes == nil {
		t.Fatal("missing authentication after reload")
	}
}
