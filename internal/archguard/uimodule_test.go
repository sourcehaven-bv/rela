package archguard

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// The UI module (DEC-QN21QLD) is the web UI in internal/dataentry and the
// desktop app in cmd/rela-desktop. It will move to its own repository, so
// it may name rela only through pkg/. These guards pin that boundary
// independently of .go-arch-lint.yml, so widening a list there cannot
// silently let the UI reach a store, a reader or an identity binder.

// uiModuleRoots are the repo-relative roots of the UI module.
var uiModuleRoots = []string{"internal/dataentry", "cmd/rela-desktop"}

// uiModulePkg is the import path of the UI module's own package tree.
const uiModulePkg = modulePath + "/internal/dataentry"

// uiTestImportExemptions are UI module test files that still import rela
// internals. It may only shrink.
var uiTestImportExemptions = map[string]string{
	"internal/dataentry/appearance_gate_test.go": "phase 6: names acl.PermSettingsEdit",
	"internal/dataentry/appearance_host_test.go": "phase 6: reads assets through rootfs",
	"internal/dataentry/custom_test.go":          "phase 6: names project.CustomDir",
	"internal/dataentry/uiconfig/quickentry_test.go": "phase 6: builds a dataentryconfig.Config " +
		"literal",
	"internal/dataentry/uiconfig/uiconfig_test.go": "phase 6: loads a metamodel fixture to " +
		"validate against",
}

// uiImportAllowed reports whether a UI module file may import path.
func uiImportAllowed(path string) bool {
	if !within(path, modulePath) {
		return true
	}
	return within(path, modulePath+"/pkg") || within(path, uiModulePkg)
}

func TestUIModuleImportsOnlyPkg(t *testing.T) {
	t.Parallel()
	files := 0
	exempted := map[string]bool{}
	for _, root := range uiModuleRoots {
		for file, imports := range importsOf(t, root) {
			files++
			for _, imp := range imports {
				if uiImportAllowed(imp) {
					continue
				}
				if _, ok := uiTestImportExemptions[file]; ok && strings.HasSuffix(file, "_test.go") {
					exempted[file] = true
					continue
				}
				t.Errorf("%s imports %s: the UI module may import rela only through pkg/", file, imp)
			}
		}
	}
	if files == 0 {
		t.Fatalf("no Go files under %v", uiModuleRoots)
	}
	for file := range uiTestImportExemptions {
		if !exempted[file] {
			t.Errorf("%s no longer imports rela internals; remove it from uiTestImportExemptions", file)
		}
	}
	for file, imports := range importsOf(t, "pkg") {
		for _, imp := range imports {
			if within(imp, uiModulePkg) {
				t.Errorf("%s imports %s: pkg/ must not depend on the UI module", file, imp)
			}
		}
	}
}

// pkgDepTagSets are the build tag sets under which pkg/ must not link the
// UI module.
var pkgDepTagSets = []string{"", "headless", "sqlite", "postgres", "memorybackend", "headless,sqlite"}

// TestPkgDepsExcludeUIModule pins that no package under pkg/ links the UI
// module, directly or through an internal package, under any build.
func TestPkgDepsExcludeUIModule(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go list")
	}
	t.Parallel()
	for _, tags := range pkgDepTagSets {
		cmd := exec.Command("go", "list", "-tags", tags, "-deps", "-f",
			"{{.ImportPath}}", "./pkg/...")
		cmd.Dir = repoRoot
		cmd.Env = append(os.Environ(), "GOFLAGS=")
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("go list -deps (tags %q): %v", tags, err)
		}
		deps := strings.Fields(string(out))
		if len(deps) == 0 {
			t.Fatalf("go list -deps (tags %q) listed nothing", tags)
		}
		for _, dep := range deps {
			if within(dep, uiModulePkg) {
				t.Errorf("pkg/ links %s under tags %q", dep, tags)
			}
		}
	}
}
