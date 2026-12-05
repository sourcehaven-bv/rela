package archguard

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// The UI modules (DEC-QN21QLD) are the web UI in internal/dataentry with the
// desktop app in cmd/rela-desktop, and the Halyard UI in internal/halyardui
// with cmd/rela-halyard. They will move to their own repositories, so they
// may name rela only through pkg/. These guards pin that boundary
// independently of .go-arch-lint.yml, so widening a list there cannot
// silently let the UI reach a store, a reader or an identity binder.

// uiModuleRoots are the repo-relative roots of the UI module.
var uiModuleRoots = []string{"internal/dataentry", "cmd/rela-desktop", "internal/halyardui", "cmd/rela-halyard"}

// uiModulePkgs are the import paths of the UI modules' own package trees.
// cmd/rela-halyard imports internal/dataentry/uiconfig for its checks of
// data-entry.yaml, as a headless rela-server does.
var uiModulePkgs = []string{modulePath + "/internal/dataentry", modulePath + "/internal/halyardui"}

func withinUIModule(path string) bool {
	return slices.ContainsFunc(uiModulePkgs, func(m string) bool { return within(path, m) })
}

// importExemption is one test file's exempt imports and why.
type importExemption struct {
	reason  string
	imports []string
}

// uiTestImportExemptions are UI module test files that still import rela
// internals, with the exact imports exempted. It may only shrink.
var uiTestImportExemptions = map[string]importExemption{
	"internal/dataentry/appearance_gate_test.go": {"phase 6: names acl.PermSettingsEdit",
		[]string{modulePath + "/internal/acl"}},
	"internal/dataentry/appearance_host_test.go": {"phase 6: reads assets through rootfs and " +
		"builds dataentryconfig values",
		[]string{modulePath + "/internal/dataentryconfig", modulePath + "/internal/rootfs"}},
	"internal/dataentry/custom_test.go": {"phase 6: names project.CustomDir",
		[]string{modulePath + "/internal/project"}},
	"internal/dataentry/uiconfig/quickentry_test.go": {"phase 6: builds a dataentryconfig.Config literal",
		[]string{modulePath + "/internal/dataentryconfig"}},
	"internal/dataentry/uiconfig/uiconfig_test.go": {"phase 6: validates a dataentryconfig file " +
		"against a metamodel fixture",
		[]string{modulePath + "/internal/dataentryconfig", modulePath + "/internal/metamodel"}},
}

// uiImportAllowed reports whether a UI module file may import path.
func uiImportAllowed(path string) bool {
	if !within(path, modulePath) {
		return true
	}
	return within(path, modulePath+"/pkg") || withinUIModule(path)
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
				ex := uiTestImportExemptions[file]
				if strings.HasSuffix(file, "_test.go") && slices.Contains(ex.imports, imp) {
					exempted[file+" "+imp] = true
					continue
				}
				t.Errorf("%s imports %s: the UI module may import rela only through pkg/", file, imp)
			}
		}
	}
	if files == 0 {
		t.Fatalf("no Go files under %v", uiModuleRoots)
	}
	for file, ex := range uiTestImportExemptions {
		if ex.reason == "" {
			t.Errorf("%s: uiTestImportExemptions entry has no reason", file)
		}
		for _, imp := range ex.imports {
			if !exempted[file+" "+imp] {
				t.Errorf("%s no longer imports %s; remove it from uiTestImportExemptions", file, imp)
			}
		}
	}
	for file, imports := range importsOf(t, "pkg") {
		for _, imp := range imports {
			if withinUIModule(imp) {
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
			t.Fatalf("go list -deps (tags %q): %v; every tag set in pkgDepTagSets must build", tags, err)
		}
		deps := strings.Fields(string(out))
		if len(deps) == 0 {
			t.Fatalf("go list -deps (tags %q) listed nothing", tags)
		}
		for _, dep := range deps {
			if withinUIModule(dep) {
				t.Errorf("pkg/ links %s under tags %q", dep, tags)
			}
		}
	}
}
