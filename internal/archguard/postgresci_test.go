package archguard

import (
	"bytes"
	"go/ast"
	"go/build"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

const (
	ciWorkflow       = ".github/workflows/ci.yml"
	postgresTestsJob = "postgres-tests"
	appbuildPkg      = modulePath + "/internal/appbuild"
)

// desktopOnlyPackages are never built with the postgres tag: the desktop app
// keeps its projects in files or in sqlite.
var desktopOnlyPackages = []string{"cmd/rela-desktop", "pkg/localbackend"}

// TestPostgresTestsRunInCI fails when a test that needs the postgres build or
// a database is not selected by the postgres job in ci.yml (BUG-TDQ7T2D).
// Such a test otherwise compiles, or skips itself, on every PR and never runs.
func TestPostgresTestsRunInCI(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go list")
	}
	t.Parallel()
	needsTag := scanPostgresPackages(t, repoRoot)
	for _, pkg := range packagesReachingAppbuild(t) {
		needsTag[pkg] = true
	}
	require.True(t, needsTag["internal/store/pgstore"], "the scan finds the postgres store")
	for _, pkg := range desktopOnlyPackages {
		assert.Contains(t, needsTag, pkg, "stale desktopOnlyPackages entry")
		delete(needsTag, pkg)
	}

	workflow, err := os.ReadFile(filepath.Join(repoRoot, ciWorkflow))
	require.NoError(t, err)
	runs := postgresJobRuns(t, workflow)

	for pkg, tagged := range needsTag {
		tests := postgresTests(t, filepath.Join(repoRoot, pkg))
		if missing := unselected(runs, pkg, tagged, tests); len(missing) > 0 {
			t.Errorf("the %s job in %s does not run %d of %d tests in %s, such as %s. "+
				"Add the whole package to a `go test` command there (with -tags postgres: %v).",
				postgresTestsJob, ciWorkflow, len(missing), len(tests), pkg, missing[0], tagged)
		}
	}
}

// goTestRun is one `go test` command of the postgres job.
type goTestRun struct {
	patterns  []string
	postgres  bool
	run, skip *regexp.Regexp
}

// unselected returns the tests of pkg that no run selects. With tagged set,
// only runs with the postgres tag count.
func unselected(runs []goTestRun, pkg string, tagged bool, tests []string) []string {
	missing := slices.Clone(tests)
	for _, r := range runs {
		if tagged && !r.postgres {
			continue
		}
		if !slices.ContainsFunc(r.patterns, func(pattern string) bool { return patternMatches(pattern, pkg) }) {
			continue
		}
		missing = slices.DeleteFunc(missing, func(test string) bool {
			return (r.run == nil || r.run.MatchString(test)) && (r.skip == nil || !r.skip.MatchString(test))
		})
	}
	return missing
}

// patternMatches reports whether a go package pattern such as ./internal/cli
// or ./internal/jobs/... names the repo-relative package pkg.
func patternMatches(pattern, pkg string) bool {
	pattern = strings.TrimSuffix(strings.TrimPrefix(pattern, "./"), "/")
	if tree, ok := strings.CutSuffix(pattern, "..."); ok {
		tree = strings.TrimSuffix(tree, "/")
		return tree == "" || pkg == tree || strings.HasPrefix(pkg, tree+"/")
	}
	return pkg == pattern
}

// workflowStep is the part of a workflow step that decides what it runs.
type workflowStep struct {
	If              string            `yaml:"if"`
	Run             string            `yaml:"run"`
	Env             map[string]string `yaml:"env"`
	ContinueOnError any               `yaml:"continue-on-error"`
}

// postgresJobRuns returns the `go test` commands that the postgres job runs,
// over all its matrix parts.
func postgresJobRuns(t *testing.T, workflow []byte) []goTestRun {
	t.Helper()
	var ci struct {
		Jobs map[string]struct {
			Strategy struct {
				Matrix struct {
					Include []map[string]string `yaml:"include"`
				} `yaml:"matrix"`
			} `yaml:"strategy"`
			Steps []workflowStep `yaml:"steps"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal(workflow, &ci))
	job := ci.Jobs[postgresTestsJob]
	var runs []goTestRun
	for _, part := range job.Strategy.Matrix.Include {
		for _, step := range job.Steps {
			if step.ContinueOnError != nil || !stepRuns(step.If, part["part"]) {
				continue
			}
			script := strings.ReplaceAll(step.Run, "\\\n", " ")
			for name, value := range step.Env {
				script = strings.ReplaceAll(script, `"$`+name+`"`, matrixValue(value, part))
			}
			for line := range strings.Lines(script) {
				if run, ok := parseGoTest(line); ok {
					runs = append(runs, run)
				}
			}
		}
	}
	return runs
}

var (
	partEquals     = regexp.MustCompile(`^\$\{\{ matrix\.part == '([^']+)' \}\}$`)
	partStartsWith = regexp.MustCompile(`^\$\{\{ startsWith\(matrix\.part, '([^']+)'\) \}\}$`)
	matrixKey      = regexp.MustCompile(`^\$\{\{ matrix\.([\w-]+) \}\}$`)
)

// stepRuns evaluates a step's `if:` for one matrix part. A condition in any
// other form counts as false, so that the guard fails rather than guesses.
func stepRuns(condition, part string) bool {
	if condition == "" {
		return true
	}
	if m := partEquals.FindStringSubmatch(condition); m != nil {
		return part == m[1]
	}
	if m := partStartsWith.FindStringSubmatch(condition); m != nil {
		return strings.HasPrefix(part, m[1])
	}
	return false
}

func matrixValue(value string, part map[string]string) string {
	if m := matrixKey.FindStringSubmatch(value); m != nil {
		return part[m[1]]
	}
	return value
}

// goTestFlags are the flags parseGoTest accepts, with whether each takes a
// value.
var goTestFlags = map[string]bool{
	"race": false, "v": false,
	"count": true, "p": true, "run": true, "shuffle": true, "skip": true, "tags": true, "timeout": true,
}

// parseGoTest reads one shell line. ok is false unless the line runs `go test`
// and a test failure fails the step. An argument it does not know makes ok
// false too. A pipe is fine, because the steps set pipefail.
func parseGoTest(line string) (run goTestRun, ok bool) {
	command, _, _ := strings.Cut(line, " | ")
	fields := strings.Fields(command)
	for len(fields) > 0 && strings.Contains(fields[0], "=") {
		fields = fields[1:]
	}
	if len(fields) < 2 || fields[0] != "go" || fields[1] != "test" {
		return goTestRun{}, false
	}
	args := fields[2:]
	for i := 0; i < len(args); i++ {
		arg := strings.Trim(args[i], `"'`)
		if strings.HasPrefix(arg, "./") {
			run.patterns = append(run.patterns, arg)
			continue
		}
		if arg == "2>&1" {
			continue
		}
		name, value, inline := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		takesValue, known := goTestFlags[name]
		if !known || !strings.HasPrefix(arg, "-") {
			return goTestRun{}, false
		}
		if takesValue && !inline {
			i++
			if i == len(args) {
				return goTestRun{}, false
			}
			value = strings.Trim(args[i], `"'`)
		}
		if !run.setFlag(name, value) {
			return goTestRun{}, false
		}
	}
	return run, true
}

// setFlag applies one go test flag. It refuses a -run or -skip value with a
// slash, which selects subtests and so never a whole test.
func (r *goTestRun) setFlag(name, value string) bool {
	switch name {
	case "tags":
		r.postgres = value == "postgres"
	case "run", "skip":
		re, err := regexp.Compile(value)
		if err != nil || strings.Contains(value, "/") {
			return false
		}
		if name == "run" {
			r.run = re
		} else {
			r.skip = re
		}
	}
	return true
}

// packagesReachingAppbuild returns the packages whose tests link the
// composition root, directly or not. Its store recipe depends on the tag.
func packagesReachingAppbuild(t *testing.T) []string {
	t.Helper()
	cmd := exec.Command("go", "list", "-tags", "postgres", "-test", "-f",
		`{{if .ForTest}}{{.ForTest}} {{join .Deps " "}}{{end}}`, "./...")
	cmd.Dir = repoRoot
	cmd.Env = append(os.Environ(), "GOFLAGS=")
	out, err := cmd.Output()
	require.NoError(t, err, "go list")
	var found []string
	for line := range strings.Lines(string(out)) {
		fields := strings.Fields(line)
		if len(fields) > 0 && slices.Contains(fields, appbuildPkg) {
			found = append(found, strings.TrimPrefix(fields[0], modulePath+"/"))
		}
	}
	require.Contains(t, found, "internal/cli")
	return found
}

// testDSNLiteral is how a test names the variable with its database URL. It
// is split here so that this file does not match.
var testDSNLiteral = []byte(`"RELA_TEST_` + `DATABASE_URL"`)

// scanPostgresPackages returns the packages under root that the postgres job
// must run. The value is true when a build constraint names the postgres tag,
// and false when only a test reads the test database URL.
func scanPostgresPackages(t *testing.T, root string) map[string]bool {
	t.Helper()
	found := map[string]bool{}
	for _, sub := range scannedRoots {
		err := filepath.WalkDir(filepath.Join(root, sub), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && skippedDirs[d.Name()] {
				return filepath.SkipDir
			}
			if d.IsDir() || filepath.Ext(path) != ".go" {
				return nil
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(root, filepath.Dir(path))
			if err != nil {
				return err
			}
			pkg := filepath.ToSlash(rel)
			constrained := constrainedOnPostgres(src)
			if constrained || (strings.HasSuffix(path, "_test.go") && bytes.Contains(src, testDSNLiteral)) {
				found[pkg] = found[pkg] || constrained
			}
			return nil
		})
		require.NoError(t, err)
	}
	return found
}

// constrainedOnPostgres reports whether the build constraint of a Go file
// names the postgres tag, negated or not.
func constrainedOnPostgres(src []byte) bool {
	for line := range strings.Lines(string(src)) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "package ") {
			return false
		}
		if !constraint.IsGoBuild(line) {
			continue
		}
		expr, err := constraint.Parse(line)
		return err == nil && mentionsTag(expr, "postgres")
	}
	return false
}

func mentionsTag(expr constraint.Expr, tag string) bool {
	switch x := expr.(type) {
	case *constraint.TagExpr:
		return x.Tag == tag
	case *constraint.NotExpr:
		return mentionsTag(x.X, tag)
	case *constraint.AndExpr:
		return mentionsTag(x.X, tag) || mentionsTag(x.Y, tag)
	case *constraint.OrExpr:
		return mentionsTag(x.X, tag) || mentionsTag(x.Y, tag)
	}
	return false
}

// postgresTests returns the top-level tests and fuzz targets in dir that the
// postgres build compiles on the CI runner.
func postgresTests(t *testing.T, dir string) []string {
	t.Helper()
	ctx := build.Default
	ctx.GOOS, ctx.GOARCH, ctx.CgoEnabled = "linux", "amd64", true
	ctx.BuildTags = []string{"postgres"}
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	var tests []string
	fset := token.NewFileSet()
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		match, err := ctx.MatchFile(dir, e.Name())
		require.NoError(t, err)
		if !match {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(dir, e.Name()), nil, parser.SkipObjectResolution)
		require.NoError(t, err)
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if ok && fn.Recv == nil && isTestName(fn.Name.Name) {
				tests = append(tests, fn.Name.Name)
			}
		}
	}
	return tests
}

func isTestName(name string) bool {
	return name != "TestMain" && (strings.HasPrefix(name, "Test") || strings.HasPrefix(name, "Fuzz"))
}

func TestParseGoTest(t *testing.T) {
	t.Parallel()
	tagged := func(patterns ...string) goTestRun { return goTestRun{patterns: patterns, postgres: true} }
	withRun, withSkip := tagged("./a"), tagged("./a")
	withRun.run = regexp.MustCompile("TestA|TestB")
	withSkip.skip = regexp.MustCompile("^(TestA$|TestB)")
	cases := []struct {
		name string
		line string
		want goTestRun
		ok   bool
	}{
		{"whole package", `go test -race -tags postgres ./internal/cli/`, tagged("./internal/cli/"), true},
		{"equals form", `go test -tags=postgres -timeout 20m ./a ./b/...`, tagged("./a", "./b/..."), true},
		{"env prefix and pipe", `X="$Y" go test -tags postgres -v ./a 2>&1 | tee a.log`, tagged("./a"), true},
		{"run flag", `go test -tags postgres -run 'TestA|TestB' ./a`, withRun, true},
		{"skip flag", `go test -tags postgres -skip=^(TestA$|TestB) ./a`, withSkip, true},
		{"other tag", `go test -tags sqlite ./a`, goTestRun{patterns: []string{"./a"}}, true},
		{"subtest selection", `go test -tags postgres -run TestA/x ./a`, goTestRun{}, false},
		{"selection from a variable", `go test -tags postgres "$SELECT" ./a`, goTestRun{}, false},
		{"ignored failure", `go test -tags postgres ./a || true`, goTestRun{}, false},
		{"trailing comment", `go test -tags postgres ./a # ./b`, goTestRun{}, false},
		{"compile only", `go test -tags postgres -c ./a`, goTestRun{}, false},
		{"comment", `# go test -tags postgres ./a`, goTestRun{}, false},
		{"other command", `go build -tags postgres ./a`, goTestRun{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := parseGoTest(tc.line)
			require.Equal(t, tc.ok, ok)
			if ok {
				assert.Equal(t, tc.want, got)
			}
		})
	}
}

func TestPostgresJobRuns(t *testing.T) {
	t.Parallel()
	runs := postgresJobRuns(t, []byte(`jobs:
  postgres-tests:
    strategy:
      matrix:
        include:
          - {part: store-a, select: '-run=^TestA$'}
          - {part: store-rest, select: '-skip=^TestA$'}
          - {part: others}
    steps:
      - uses: actions/checkout@v7
      - if: ${{ startsWith(matrix.part, 'store-') }}
        env: {SELECT: '${{ matrix.select }}'}
        run: go test -tags postgres "$SELECT" ./store
      - if: ${{ matrix.part == 'others' }}
        run: |
          go test -tags postgres \
            ./internal/a/... ./internal/b
          go test -tags postgres -run TestA ./internal/c/
          go test ./internal/untagged
      - if: ${{ matrix.part == 'removed' }}
        run: go test -tags postgres ./internal/d
      - continue-on-error: true
        run: go test -tags postgres ./internal/d
  sqlite:
    steps:
      - run: go test -tags postgres ./internal/d
`))
	tests := []string{"TestA", "TestB"}
	cases := []struct {
		pkg     string
		tagged  bool
		missing []string
	}{
		{"store", true, []string{}},
		{"internal/a", true, []string{}},
		{"internal/a/sub", true, []string{}},
		{"internal/ab", true, tests},
		{"internal/b", true, []string{}},
		{"internal/b/sub", true, tests},
		{"internal/c", true, []string{"TestB"}},
		{"internal/d", true, tests},
		{"internal/untagged", false, []string{}},
		{"internal/untagged", true, tests},
	}
	for _, tc := range cases {
		t.Run(tc.pkg, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.missing, unselected(runs, tc.pkg, tc.tagged, tests))
		})
	}
}

func TestScanPostgresPackages(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for path, src := range map[string]string{
		"internal/tagged/a_test.go":   "//go:build postgres\n\npackage tagged\n\nfunc TestA() {}\n",
		"internal/tagged/b_test.go":   "//go:build !postgres\n\npackage tagged\n\nfunc TestB() {}\n",
		"internal/tagged/c_test.go":   "package tagged\n\nfunc TestC() {}\nfunc TestMain() {}\nfunc helper() {}\n",
		"internal/negated/a.go":       "//go:build !postgres && !sqlite\n\npackage negated\n",
		"internal/database/a_test.go": "package database\n\nconst env = \"RELA_TEST_DATABASE_URL\"\n",
		"internal/plain/a_test.go":    "// Package plain skips without RELA_TEST_DATABASE_URL on postgres.\npackage plain\n",
		"internal/sqlite/a.go":        "//go:build sqlite\n\npackage sqlite\n",
		"internal/x/testdata/a.go":    "//go:build postgres\n\npackage testdata\n",
		"cmd/tool/main.go":            "//go:build postgres || sqlite\n\npackage main\n",
		"pkg/late/a.go":               "package late\n\n//go:build postgres\n",
	} {
		file := filepath.Join(root, path)
		require.NoError(t, os.MkdirAll(filepath.Dir(file), 0o755))
		require.NoError(t, os.WriteFile(file, []byte(src), 0o600))
	}
	assert.Equal(t, map[string]bool{
		"cmd/tool": true, "internal/database": false, "internal/negated": true, "internal/tagged": true,
	}, scanPostgresPackages(t, root))
	assert.Equal(t, []string{"TestA", "TestC"}, postgresTests(t, filepath.Join(root, "internal", "tagged")))
}
