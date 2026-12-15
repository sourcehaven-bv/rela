package entitymanager

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	hookOn  = "on"
	hookOff = "off"
	noWrite = "no write"
)

// hookClassification places every exported write entry point of the
// package as hook-on or hook-off, each with a reason (RES-CMIRNKV C10).
var hookClassification = map[string]struct{ verdict, reason string }{
	"Manager.CreateEntity":            {hookOn, "a caller's create"},
	"Manager.UpdateEntity":            {hookOn, "a caller's whole-entity save"},
	"Manager.PatchEntity":             {hookOn, "a caller's partial update"},
	"CreateBatch":                     {hookOn, "a caller's creates, hooked in prepareBatch"},
	"CreateLinked":                    {hookOn, "a caller's create, hooked in prepareLinkedCreate"},
	"Changesets.Apply":                {hookOn, "the accepted creates and patches, hooked in applyRun.prepareWrites"},
	"Changesets.Check":                {noWrite, "judges a selection on a store that refuses writes"},
	"Changesets.CheckResolution":      {noWrite, "reads one row"},
	"ScopedUpdates.PatchEntity":       {hookOn, "goes through Manager.PatchEntity"},
	"UpdateGrant.PatchEntity":         {hookOn, "goes through patchEntity, as Manager.PatchEntity"},
	"PatchWithRelations":              {hookOn, "goes through patchEntity, as Manager.PatchEntity"},
	"IfMatchDeletes.DeleteEntity":     {hookOff, "a delete proposes no values"},
	"IfMatchDeletes.DeleteRelation":   {hookOff, "hooks run on entities only"},
	"IfMatchDeletes.SoftDeleteEntity": {hookOff, "sets rela's deletion marker, not caller values"},
	"SoftDeletes.SoftDeleteEntity":    {hookOff, "sets rela's deletion marker, not caller values"},
	"SoftDeletes.RestoreEntity":       {hookOff, "writes back values rela stored before"},
	"SoftDeletes.FindSoftDeleted":     {noWrite, "reads only"},
	"Recreator.RecreateEntity":        {hookOff, "writes back values rela stored before"},
	"Manager.DeleteEntity":            {hookOff, "a delete proposes no values"},
	"Manager.DeleteEntityFace":        {hookOff, "a delete proposes no values"},
	"SoftDeleteEntity":                {hookOff, "sets rela's deletion marker, not caller values"},
	"PurgeSoftDeleted":                {hookOff, "a delete proposes no values"},
	"RestoreEntity":                   {hookOff, "writes back values rela stored before"},
	"RecreateEntity":                  {hookOff, "writes back values rela stored before"},
	"Manager.RenameEntity":            {hookOff, "changes the id, not property values"},
	"Manager.CreateRelation":          {hookOff, "hooks run on entities only"},
	"Manager.UpdateRelation":          {hookOff, "hooks run on entities only"},
	"Manager.DeleteRelation":          {hookOff, "hooks run on entities only"},
	"Manager.ReplaceRelations":        {hookOff, "hooks run on entities only"},
	"Manager.CopyState":               {hookOff, "copies values rela produced"},
	"CopyAffordances.CopyState":       {hookOff, "copies values rela produced"},
	"Converter.Convert":               {hookOff, "a type conversion carries values rela produced"},
	"TaskItemConverter.Convert":       {hookOff, "a type conversion carries values rela produced"},
	"Attachments.StampAttachments":    {hookOff, "stamps file properties, which hooks never see"},
	"VersionTags.TagCurrent":          {hookOff, "writes version tags, not property values"},
	"VersionTags.TagVersion":          {hookOff, "writes version tags, not property values"},
	"VersionTags.UntagVersion":        {hookOff, "writes version tags, not property values"},
	"Manager.Elevated":                {hookOff, "a cascade handle; cascade writes skip the hook"},

	"Manager.AuthorizeUpdate":         {noWrite, "authorizes only"},
	"Changesets.Plan":                 {noWrite, "checks a proposed write on a handle that refuses store writes"},
	"Changesets.PreviewDelete":        {noWrite, "reads only"},
	"Changesets.Readable":             {noWrite, "reads only"},
	"Manager.ValidateCreate":          {noWrite, "validates only"},
	"CheckCreate":                     {noWrite, "checks only"},
	"CheckLinkedRelation":             {noWrite, "checks only"},
	"CheckUpdateFields":               {noWrite, "checks only"},
	"CheckRelate":                     {noWrite, "checks only"},
	"FindSoftDeleted":                 {noWrite, "reads only"},
	"SupportsSoftDelete":              {noWrite, "reads only"},
	"ChecksRelation":                  {noWrite, "reads only"},
	"FieldGated":                      {noWrite, "returns a handle whose writes are listed here"},
	"Converter.Definition":            {noWrite, "reads only"},
	"Converter.Offers":                {noWrite, "reads only"},
	"Converter.Preview":               {noWrite, "reads only"},
	"TaskItemConverter.Definition":    {noWrite, "reads only"},
	"TaskItemConverter.Offers":        {noWrite, "reads only"},
	"TaskItemConverter.Preview":       {noWrite, "reads only"},
	"ScopedUpdates.Pin":               {noWrite, "records a row in memory"},
	"VersionTags.WriteAsSeen":         {noWrite, "sets up the context of a later PatchEntity"},
	"Attachments.WithWriteRecheck":    {noWrite, "returns a handle"},
	"Attachments.Acquire":             {noWrite, "takes a lock"},
	"CopiesForSource":                 {noWrite, "reads only"},
	"CopyAffordances.CopiesForSource": {noWrite, "reads only"},
}

// writerTypes are the types whose exported methods act through a Manager.
// The test adds every other type with a field of type *Manager or
// UpdateGrant.
var writerTypes = []string{
	"Manager", "UpdateGrant", "Converter", "TaskItemConverter", "ScopedUpdates", "VersionTags", "Attachments",
	"CopyAffordances", "Recreator", "SoftDeletes", "IfMatchDeletes",
}

// writeHandles are the parameter and field types that carry write authority.
var writeHandles = []string{"Manager", "UpdateGrant"}

// TestSaveHook_EveryWriteEntryPointIsClassified fails when an exported
// entry point that acts through a Manager is not in hookClassification, so
// a new write path cannot skip the hook unnoticed.
func TestSaveHook_EveryWriteEntryPointIsClassified(t *testing.T) {
	found := map[string]bool{}
	fset := token.NewFileSet()
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var files []*ast.File
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	types := slices.Clone(writerTypes)
	for _, f := range files {
		types = append(types, holdersOfWriteHandles(f)...)
	}
	for _, f := range files {
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || !fn.Name.IsExported() {
				continue
			}
			if fn.Recv != nil {
				if recv := typeName(fn.Recv.List[0].Type); slices.Contains(types, recv) {
					found[recv+"."+fn.Name.Name] = true
				}
				continue
			}
			if takesWriteHandle(fn) && !strings.HasPrefix(fn.Name.Name, "New") && fn.Name.Name != "AttachmentsOf" {
				found[fn.Name.Name] = true
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(found)) {
		if _, ok := hookClassification[name]; !ok {
			t.Errorf("%s is not classified as hook-on, hook-off or no write", name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(hookClassification)) {
		if !found[name] {
			t.Errorf("%s is classified but no longer exists", name)
		}
	}
}

func typeName(e ast.Expr) string {
	if s, ok := e.(*ast.StarExpr); ok {
		e = s.X
	}
	if id, ok := e.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

func takesWriteHandle(fn *ast.FuncDecl) bool {
	for _, p := range fn.Type.Params.List {
		if slices.Contains(writeHandles, typeName(p.Type)) {
			return true
		}
	}
	return false
}

// holdersOfWriteHandles returns the struct types of f with a field whose
// type is one of writeHandles.
func holdersOfWriteHandles(f *ast.File) []string {
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		ts, ok := n.(*ast.TypeSpec)
		if !ok {
			return true
		}
		st, ok := ts.Type.(*ast.StructType)
		if !ok {
			return false
		}
		for _, fld := range st.Fields.List {
			if slices.Contains(writeHandles, typeName(fld.Type)) {
				out = append(out, ts.Name.Name)
				break
			}
		}
		return false
	})
	return out
}
