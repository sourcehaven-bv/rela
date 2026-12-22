# rela project justfile

# Variables
build_dir := "bin"
# Keep in sync with the arch-lint job in .github/workflows/ci.yml.
go_arch_lint_version := "v1.15.0"
# Each golangci-lint run type-checks the whole module and can use GBs of RAM.
# GOMEMLIMIT makes Go free memory sooner; --allow-serial-runners makes a second
# run wait for the first instead of overlapping with it.
golangci_lint := "GOMEMLIMIT=${GOMEMLIMIT:-1500MiB} golangci-lint run --allow-serial-runners"
go_packages := "$(go list ./...)"

# Default recipe
default: lint test build

# ── Build ──

# Build the CLI binary
build-cli:
    @echo "Building rela CLI..."
    @mkdir -p {{build_dir}}
    CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o {{build_dir}}/rela ./cmd/rela

# Build the API server (no web UI; rela-deck, in its own repository, adds it)
build-server:
    @echo "Building rela-server..."
    @mkdir -p {{build_dir}}
    CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o {{build_dir}}/rela-server ./cmd/rela-server

# Build rela-server with call tracing injected via a build overlay (tools/seqtrace/README.md)
seqtrace-build tags="":
    go run ./tools/seqtrace/cmd/seqtrace overlay -out .ignored/seqtrace -tags={{tags}}
    go build -tags={{tags}} -overlay .ignored/seqtrace/overlay.json -o .ignored/seqtrace/rela-server ./cmd/rela-server

# Run the traced rela-server. The default root records HTTP requests only.
seqtrace-run project root="internal/httpapi\\.requestStats\\.":
    SEQTRACE_OUT=.ignored/seqtrace/trace.jsonl SEQTRACE_ROOT='{{root}}' .ignored/seqtrace/rela-server -project {{project}}

# Draw Mermaid sequence diagrams from the last trace (flags: see the README)
seqtrace-diagram *args:
    go run ./tools/seqtrace/cmd/seqtrace diagram {{args}}

# Trace a postgres + ACL deployment, built from a copy of this checkout, and draw its sequence diagrams
seqtrace-demo:
    tools/seqtrace/demo/run.sh

# Compare the demo's request flows between REF and the working tree (tools/seqtrace/README.md)
seqtrace-compare ref="origin/develop":
    SEQTRACE_REF={{quote(ref)}} SEQTRACE_LABEL=base SEQTRACE_OPEN=0 tools/seqtrace/demo/run.sh
    SEQTRACE_LABEL=head SEQTRACE_OPEN=0 tools/seqtrace/demo/run.sh
    go run ./tools/seqtrace/cmd/seqtrace diff .ignored/seqtrace-demo/base/diagrams .ignored/seqtrace-demo/head/diagrams | tee .ignored/seqtrace-demo/compare.md

# archplan (https://github.com/vloothuis/archplan): edit the target architecture
# in a browser and plan the change with an agent. State lives in .archplan/.
archplan_version := "v26.11.4"
# The commit archplan_version points at. CI installs this commit, so a moved
# tag cannot change what runs there. Finding ids differ between versions:
# bump all three together and re-record .archplan/baseline.json.
archplan_commit := "7923880257f787e7c1c4d3afc31dad62f41d42f9"
archplan_go_version := "v0.2611.4"

# Run archplan (default: open the editor). Uses `archplan` from PATH, else uvx.
archplan *args="up --open":
    #!/usr/bin/env bash
    set -euo pipefail
    if command -v archplan >/dev/null; then exec archplan {{args}}; fi
    exec uvx --from "git+https://github.com/vloothuis/archplan@{{archplan_version}}" archplan {{args}}

# The Go half of the export list in .archplan/config.json (export-ts is the SPA half). Run `just archplan export`, which merges both and adds the //archplan: declarations.
archplan-export out=".archplan/model.archmodel.json":
    #!/usr/bin/env bash
    set -euo pipefail
    # third_party holds forked upstream code that rela does not design.
    args=(-o {{quote(out)}} -exclude third_party)
    for f in .ignored/seqtrace-demo/head/diagrams/steps.json .ignored/seqtrace-demo/diagrams/steps.json; do
        if [ -f "$f" ]; then args+=(-steps "$f"); break; fi
    done
    go run "github.com/vloothuis/archplan/exporters/archplan-go@{{archplan_go_version}}" "${args[@]}"

# Trace every route family, export with declarations and git history, and list the archplan findings
archplan-security:
    SEQTRACE_SUITE=routes SEQTRACE_OPEN=0 just seqtrace-demo
    @# archplan ci exports as archplan export does. ARCHPLAN_CI_TRUST approves the export commands for this run only.
    @# Exit 1 means new findings, not a failed export.
    ARCHPLAN_CI_TRUST=1 just archplan ci --json > /dev/null || [ $? -eq 1 ]
    just archplan hotspots
    -just archplan check --all

# Entry points, guards and sinks a change touches (default: against origin/develop)
archplan-blast ref="origin/develop":
    just archplan blast --diff {{ref}}

# Build the PostgreSQL-backed CLI binary (rela-postgres)
build-cli-postgres:
    @echo "Building rela-postgres CLI..."
    @mkdir -p {{build_dir}}
    CGO_ENABLED=0 go build -tags postgres -trimpath -ldflags "-s -w" -o {{build_dir}}/rela-postgres ./cmd/rela

# Build the PostgreSQL-backed API server (rela-server-postgres)
build-server-postgres:
    @echo "Building rela-server-postgres..."
    @mkdir -p {{build_dir}}
    CGO_ENABLED=0 go build -tags postgres -trimpath -ldflags "-s -w" -o {{build_dir}}/rela-server-postgres ./cmd/rela-server

# Build the SQLite-backed CLI binary (rela-sqlite)
build-cli-sqlite:
    @echo "Building rela-sqlite CLI..."
    @mkdir -p {{build_dir}}
    CGO_ENABLED=0 go build -tags sqlite -trimpath -ldflags "-s -w" -o {{build_dir}}/rela-sqlite ./cmd/rela

# Build the SQLite-backed API server (rela-server-sqlite)
build-server-sqlite:
    @echo "Building rela-server-sqlite..."
    @mkdir -p {{build_dir}}
    CGO_ENABLED=0 go build -tags sqlite -trimpath -ldflags "-s -w" -o {{build_dir}}/rela-server-sqlite ./cmd/rela-server

# Build the docs CLI (rela-docs). It links no web UI and no browser, so
# manuals with screenshot{} or page{} islands are built with rela-deck-docs
# from the rela-deck repository.
build-docs:
    @echo "Building rela-docs..."
    @mkdir -p {{build_dir}}
    CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o {{build_dir}}/rela-docs ./cmd/rela-docs

# Build the docs CLI against the POSTGRES backend (rela-docs-postgres).
#
# Same binary as build-docs, one build tag different — which is the whole
# point: the storage backend is chosen at compile time, so a manual that wants
# to photograph a postgres-only capability (version history, whose
# HistoryReader only pgstore implements) has to be built here. On the default
# build that page can only ever show "not available for this deployment".
#
# Its screenshot{}/api{} temp project is pinned to a PRIVATE, randomly-named
# scratch schema that is dropped at teardown, so a docs build never writes the
# manual's fixture into the operator's real data.
build-docs-postgres:
    @echo "Building rela-docs-postgres..."
    @mkdir -p {{build_dir}}
    CGO_ENABLED=0 go build -tags postgres -trimpath -ldflags "-s -w" -o {{build_dir}}/rela-docs-postgres ./cmd/rela-docs

# Build all binaries
build: build-cli build-server build-docs

# Build the postgres-tagged binaries (FS binaries unaffected)
build-postgres: build-cli-postgres build-server-postgres

# Build the sqlite-tagged binaries (FS binaries unaffected)
build-sqlite: build-cli-sqlite build-server-sqlite

# Install CLI to ~/bin
#
# Installs both backend variants: the default FS build (`rela`,
# `rela-server`) and the postgres build (`rela-postgres`,
# `rela-server-postgres`). The two are separate binaries because the backend
# is chosen at compile time by build tag, and a project on postgres reaches
# for the `-postgres` names — so installing only the FS pair leaves those
# stale, and a fix appears not to land.
install: build-cli build-server build-cli-postgres build-server-postgres
    @echo "Installing rela, rela-server and their postgres variants to ~/bin..."
    @mkdir -p ~/bin
    @install {{build_dir}}/rela ~/bin/rela
    @install {{build_dir}}/rela-server ~/bin/rela-server
    @install {{build_dir}}/rela-postgres ~/bin/rela-postgres
    @install {{build_dir}}/rela-server-postgres ~/bin/rela-server-postgres
    @echo "Done! Make sure ~/bin is in your PATH."

# Clean build artifacts
clean:
    @echo "Cleaning..."
    rm -rf {{build_dir}}
    go clean -cache -testcache

# ── Test ──

# Run tests with race detection. -shuffle=on randomizes test order to
# surface inter-test ordering dependencies; on failure the seed is
# printed (reproduce with -shuffle=<seed>).
test:
    @echo "Running tests..."
    go test -race -cover -shuffle=on {{go_packages}}

# Run tests with verbose output
test-verbose:
    @echo "Running tests (verbose)..."
    go test -race -cover -shuffle=on -v {{go_packages}}

# Run the postgres-tagged tests against a real PostgreSQL.
# Requires RELA_TEST_DATABASE_URL, e.g.:
#   RELA_TEST_DATABASE_URL=postgres://user@127.0.0.1:5432/rela_test?sslmode=disable just test-postgres
# Without it, the pgstore conformance suite skips (so this stays a no-op-safe target).
#
# Set RELA_TEST_DATABASE_REQUIRED=1 to turn that skip into a hard failure —
# use it anywhere "pgstore is green" is treated as a gate rather than a
# convenience, since a skip and a pass look identical in the exit code. CI's
# Postgres Backend job sets it. This suite is the ONLY enforcement of the
# backend-parity rule, so if you are changing store behaviour, run it.
#
# It covers internal/jobs too, for the same reason: the job queue's memory and
# postgres backends must satisfy one conformance suite, and a memory-only run
# cannot see backend-specific breakage. Two such bugs were caught this way — a
# NUL byte in the dedupe fingerprint that PostgreSQL rejects outright, and an
# attempt counter kept in the job payload, which the memory backend preserves
# and postgres discards (so RetryNever ran four times).
#
# The packages are those of CI's "Postgres Backend" job in ci.yml.
test-postgres:
    @echo "Running postgres tests (needs RELA_TEST_DATABASE_URL)..."
    go test -race -tags postgres ./internal/store/pgstore/... ./internal/jobs/...
    go test -race ./internal/comments/... ./internal/schedulerstate/... ./internal/flowrun/... \
        ./internal/channels/pgchannels/ ./internal/audit/pgaudit/ ./internal/datamigration/... \
        ./internal/lease/pglease/ ./internal/piles/pgpiles/ ./internal/proposals/... \
        ./internal/records/pgrecords/
    go test -race -tags postgres -p 1 -timeout 20m ./internal/appbuild/... ./internal/apptest/ \
        ./internal/cli/ ./internal/dataentrywire/ ./internal/docscli/ \
        ./internal/entitymanager/ ./internal/mcp/ ./internal/mcpwire/ ./internal/tenant/ \
        ./internal/tenanthost/ ./internal/visibility/ ./pkg/reladocs/ ./pkg/relaserver/
    go test -tags postgres -timeout 20m ./internal/httpapi/
    go test -race -tags postgres -run 'TestStoreEventBridge|TestWebhookConflict' ./internal/httpapi/
    RELA_DATABASE_URL="$RELA_TEST_DATABASE_URL" go test -race -tags postgres ./internal/docssite/

# Run the attachment scan tests against a REAL clamd (needs clamav-daemon
# running locally). Every other scan test substitutes a stub `sh -c` command,
# which exercises rela's plumbing but cannot see that clamdscan needs its config
# file bound into the sandbox, or that --fdpass cannot cross the namespace
# boundary — the bugs behind TKT-ZP1EE3, which shipped with a fully green suite.
#
# Opt-in via RELA_TEST_CLAMD (like RELA_TEST_DATABASE_URL) so it is a failure,
# not a skip, when you asked for it. Covers the scan command through the real
# sandbox; for the systemd layer use `just test-clamav-vm`.
test-clamav:
    @echo "Running clamd integration tests (needs a running clamav-daemon)..."
    RELA_TEST_CLAMD=1 go test -race -run 'TestClamd' -v ./internal/attachment/...

# Full end-to-end verification in a throwaway Debian VM: real clamd, real
# bubblewrap, the systemd unit AS PUBLISHED in the guide, real HTTP uploads.
#
# This is the only thing that covers the systemd layer. A conventionally
# hardened unit silently disables the sandbox, and because scanning is
# fail-closed the symptom is "every upload rejected" — not a crash. The script
# also breaks each of the three directives in turn and asserts that rela still
# fails closed and still warns.
#
# Needs limactl (brew install lima). First run downloads a Debian image and the
# ClamAV signature databases; the VM is reused afterwards.
test-clamav-vm:
    @./scripts/clamav-vm-test.sh

# Verify the binaries compile under every backend build tag. Cheap guard
# that no build-tag seam drifted; mirrors the CI compile matrix.
build-check-tags:
    @echo "Compiling all backend build-tag combinations..."
    go build ./...
    go build -tags memorybackend ./...
    go build -tags postgres ./...
    go build -tags sqlite ./...
    @echo "All build-tag combinations compile."

# ── E2E Tests ──

# Run tests with coverage profile
test-coverage:
    @echo "Running tests with coverage..."
    go test -race -shuffle=on -coverprofile=coverage.out -covermode=atomic {{go_packages}}

# Generate and display coverage report
coverage: test-coverage
    @echo "Generating coverage report..."
    go tool cover -func=coverage.out

# Check coverage meets floor thresholds (uses go-test-coverage)
coverage-check: test-coverage
    @echo "Checking coverage thresholds..."
    go-test-coverage --config=.testcoverage.yml

# Generate HTML coverage report
coverage-html: test-coverage
    @echo "Generating HTML coverage report..."
    go tool cover -html=coverage.out -o coverage.html
    @echo "Coverage report generated: coverage.html"

# Reachability floor: every line executed at least once by ANY test (unit +
# cross-package + postgres-tagged), or explicitly dismissed with a reasoned
# // coverage-ignore. This is a FLOOR, not a quality gate — see scripts/reachability.sh.
# Report-only for now (no threshold): establishes the honest baseline. Set
# RELA_TEST_DATABASE_URL to include the postgres leg.
reachability:
    ./scripts/reachability.sh

# Run fuzz tests (30 seconds each)
fuzz:
    @echo "Running fuzz tests..."
    go test -run='^$$' -fuzz='^FuzzParseDocument$$' -fuzztime=30s ./internal/markdown/
    go test -run='^$$' -fuzz='^FuzzParseEntityID$$' -fuzztime=30s ./internal/entity/
    go test -run='^$$' -fuzz='^FuzzValidateID$$' -fuzztime=30s ./internal/entity/

# Run the hot-path benchmarks (dry-run validation, affordance verdicts,
# search, write-path validation, plus the pre-existing markdown-parse
# benchmark in internal/lua). The pgstore graphquery benchmark is
# DB-gated and postgres-tagged — run it via:
#   go test -tags postgres -run='^$' -bench=. ./internal/store/pgstore/
bench:
    @echo "Running benchmarks..."
    go test -run='^$$' -bench=. -benchmem ./internal/entitymanager/ ./internal/affordances/ ./internal/search/ ./internal/validation/ ./internal/lua/

# The postgres scale run (TKT-UHKZKOB), as the weekly "Scale run" workflow
# runs it: seed prototypes/perf/project at each scale, measure rela-server's
# key endpoints, run the size-parameterised benchmarks and compare them with
# the last passing run, then write {{out}}/report.md. Needs RELA_DATABASE_URL
# pointing at a scratch database (each scale gets its own schema, dropped
# afterwards) and benchstat on PATH. Exits 1 when a limit in
# tools/scalerun/scalerun.yaml is broken. See docs/postgres-scale-run.md.
scale-run scales="1,5" out=".ignored/scalerun/out" baseline=".ignored/scalerun/bench-baseline.txt":
    #!/usr/bin/env bash
    set -uo pipefail
    : "${RELA_DATABASE_URL:?point RELA_DATABASE_URL at a scratch postgres database}"
    # scalerun exits 1 for a broken limit and 2 for a run that could not
    # measure; every other failure here exits 2 too, so 1 always means a
    # limit. After a failed measuring step the recipe keeps going, so the
    # report still shows what was measured, and exits with the first
    # failure at the end.
    bin="{{out}}/bin"
    mkdir -p "$bin" || exit 2
    go build -tags postgres -o "$bin/rela-postgres" ./cmd/rela || exit 2
    go build -tags postgres -o "$bin/rela-server-postgres" ./cmd/rela-server || exit 2
    go build -o "$bin/scalerun" ./tools/scalerun/cmd/scalerun || exit 2
    rc=0
    "$bin/scalerun" run -rela "$bin/rela-postgres" -server "$bin/rela-server-postgres" \
      -scales "{{scales}}" -out "{{out}}" -commit "$(git rev-parse --short HEAD)" || rc=$?
    # Six samples each: benchstat needs at least that many for a confidence
    # interval. -cpu pins the name suffix (BenchmarkX-4), or a runner with
    # another core count would match no baseline row.
    bench=(-bench-note "The benchmarks failed; see bench.txt in the artifact.")
    if RELA_TEST_DATABASE_URL="${RELA_TEST_DATABASE_URL:-$RELA_DATABASE_URL}" \
        go test -tags postgres -run '^$' -count 6 -cpu 4 -timeout 30m \
        -bench '^Benchmark(GraphQuery|SearchBackend|Search|Check_WhenThen)$' \
        ./internal/store/pgstore/ ./internal/search/ ./internal/validation/ > "{{out}}/bench.txt"; then
      bench=(-bench-old "{{baseline}}" -bench-new "{{out}}/bench.txt")
    else
      echo "benchmarks failed; see {{out}}/bench.txt" >&2
      [[ $rc -ne 0 ]] || rc=2
    fi
    check_rc=0
    "$bin/scalerun" check -results "{{out}}/results.json" "${bench[@]}" || check_rc=$?
    [[ $rc -ne 0 ]] || rc=$check_rc
    # Only a passing run becomes the baseline, so a regression cannot hide
    # by becoming the thing the next run is compared with.
    if [[ $rc -eq 0 ]]; then cp "{{out}}/bench.txt" "{{baseline}}" || exit 2; fi
    exit $rc

# Run quick fuzz tests (5 seconds each)
fuzz-short:
    @echo "Running quick fuzz tests..."
    go test -run='^$$' -fuzz='^FuzzParseDocument$$' -fuzztime=5s ./internal/markdown/
    go test -run='^$$' -fuzz='^FuzzParseEntityID$$' -fuzztime=5s ./internal/entity/
    go test -run='^$$' -fuzz='^FuzzValidateID$$' -fuzztime=5s ./internal/entity/

# Run EVERY fuzz target briefly (discovery-based; the weekly CI sweep
# runs this with the default budget). KNOWN RED until BUG-RHFHTH is
# fixed: FuzzGenerateShortID reliably finds the GenerateShortID
# prefix-validation bug.
fuzz-all fuzztime="25s":
    FUZZTIME='{{fuzztime}}' scripts/fuzz-all.sh

# ── Lint & Format ──

# Run Go linter on the default build and on every backend build tag, as CI does
lint:
    @echo "Running Go linter..."
    {{golangci_lint}} --build-tags maildemo,mailmanual
    {{golangci_lint}} --build-tags sqlite
    {{golangci_lint}} --build-tags postgres
    {{golangci_lint}} --build-tags memorybackend

# Check for known vulnerabilities (govulncheck with OSV filter)
govulncheck:
    @echo "Running govulncheck..."
    scripts/govulncheck-filtered.sh

# Test the script that picks the security scan's `go get` targets
govulncheck-fixable-test:
    scripts/govulncheck-fixable-test.sh

# Test the filter behind the scheduled ygows fork advisory check
ygows-advisories-test:
    scripts/ygows-advisories-test.sh

# Check architecture boundaries
arch-lint:
    @echo "Checking architecture boundaries..."
    go-arch-lint check
    go test -count=1 ./internal/archguard -run ^TestFilesystemBoundary

# Compile build-tag-gated Go files — the default build skips them, so they rot
tagged-tests:
    @echo "Compiling build-tag-gated files..."
    scripts/check-tagged-tests.sh

# Test the tagged-build guard itself (run this after changing its parser)
tagged-tests-test:
    @echo "Testing the tagged-build guard..."
    scripts/check-tagged-tests-test.sh

# Check type load lines (god-object linter). Existing offenders are
# grandfathered with //plimsoll:max-* directives at the declaration site;
# ratchet those down over time (TKT-N0IKN9).
# The tool module pins x/tools to read Go 1.27 export data.
plimsoll:
    @echo "Checking type load lines (god-object lint)..."
    go tool -modfile=tools/lint/go.mod plimsoll ./...

# Run linter with auto-fix
lint-fix:
    @echo "Running linter with auto-fix..."
    {{golangci_lint}} --fix --build-tags maildemo,mailmanual
    {{golangci_lint}} --fix --build-tags sqlite
    {{golangci_lint}} --fix --build-tags postgres
    {{golangci_lint}} --fix --build-tags memorybackend

# Lint markdown files
lint-md:
    @echo "Linting markdown files..."
    npx markdownlint-cli2 "**/*.md" "#node_modules" "#**/node_modules"

# Lint and fix markdown files
lint-md-fix:
    @echo "Linting and fixing markdown files..."
    npx markdownlint-cli2 --fix "**/*.md" "#node_modules" "#**/node_modules"

# Format Go code
fmt:
    @echo "Formatting code..."
    go fmt ./...
    goimports -w -local github.com/Sourcehaven-BV/rela .

# Run go vet
vet:
    @echo "Running go vet..."
    go vet ./...

# ── CI & Checks ──

# Comment discipline. The gate (commented-code) is clean and enforced in CI;
# the report surfaces the advisory rules whose backlog is still being worked
# down. Keep commentlint_version in sync with .github/workflows/ci.yml.
commentlint_version := "v0.3.1"
comment-lint:
    @echo "==> commentlint (gate)"
    go run github.com/sourcehaven-bv/commentlint@{{commentlint_version}} -rules commented-code,doclink ./internal ./cmd ./pkg

# No comments inside function bodies and a cap on function doc length
# (TKT-GL18KOA). Findings are held in tools/commentbody/baseline.json, which
# may only shrink; see tools/commentbody/doc.go.
comment-body:
    @echo "==> commentbody (gate)"
    go run ./tools/commentbody

# Lock in a lower baseline after removing comments.
comment-body-update:
    go run ./tools/commentbody -update

# Weekly mutation sweep, run locally: finds operators that no test guards
# (tools/mutsweep/doc.go). Takes minutes per package.
# Fails with 1 on findings and on a broken sweep; the last lines say which.
mutation-sweep *packages:
    go run ./tools/mutsweep/cmd/mutsweep {{packages}}

# Accept what the sweep finds now as the new baseline of the packages.
# Add -allow-shrink before the packages when many entries are gone at once.
mutation-sweep-update *packages:
    go run ./tools/mutsweep/cmd/mutsweep -update {{packages}}

# One invocation per rule, because the cross-comment rules replace the
# per-comment output rather than adding to it — a single run would silently
# report only one of them.
#
# Advisory comment findings, worst-first. Never fails; this is a worklist.
comment-report rule="":
    #!/usr/bin/env bash
    set -uo pipefail
    if [ -n "{{rule}}" ]; then
        go run github.com/sourcehaven-bv/commentlint@{{commentlint_version}} \
            -rules "{{rule}}" -rank -top 40 ./internal ./cmd
        exit 0
    fi
    for rule in restatement param-contract nil-contract duplication; do
        echo "==> commentlint $rule"
        go run github.com/sourcehaven-bv/commentlint@{{commentlint_version}} \
            -rules "$rule" -rank -top 40 ./internal ./cmd || true
    done

# Run all checks (lint + arch-lint + lint-md + test)
check: lint arch-lint plimsoll comment-lint comment-body lint-md test

# Regenerate everything derived from the canonical icon table
# (internal/dataentryconfig/icondefs): the Go allowlist, the SPA registry, and
# the documentation table.
#
# The docs half writes into the GUIDE ENTITY, which `just docs` then renders to
# docs/data-entry.md — hence the ordering in `docs` below. Writing to docs/
# directly would be reverted on the next docs run.
generate-icons:
    @go run ./cmd/gen-icons -root "{{justfile_directory()}}"

# Generate docs from rela entities via mdcomp
docs: build-cli generate-icons
    @echo "Generating documentation..."
    @./scripts/generate-docs.sh

# Check that committed docs are up to date with entities
docs-check: docs
    @echo "Checking docs are up to date..."
    git diff --exit-code docs/ README.md docs-project/ || \
        (echo "" && echo "ERROR: docs/, README.md or docs-project/ is out of date." && \
         echo "Run 'just docs' and commit the changes." && exit 1)
    @echo "✓ Docs are up to date."

# Run full CI pipeline (check + coverage + build + docs)
ci: check coverage-check build docs-check

# ── Dependencies & Tools ──

# Install development tools
install-tools:
    @echo "Installing development tools..."
    @echo "Installing golangci-lint from tools/lint (same install path as CI)..."
    GOWORK=off go install -C tools/lint github.com/golangci/golangci-lint/v2/cmd/golangci-lint
    @echo "Installing goimports..."
    go install golang.org/x/tools/cmd/goimports@latest
    @echo "Installing go-test-coverage..."
    go install github.com/vladopajic/go-test-coverage/v2@latest
    @echo "Installing go-arch-lint {{go_arch_lint_version}}..."
    go install github.com/fe3dback/go-arch-lint@{{go_arch_lint_version}}
    @echo "Done!"

# Install git hooks. Each hook is a stub that runs scripts/<hook> from the
# checked-out tree, so edits to the scripts take effect without a reinstall and
# every worktree runs its own branch's version.
install-hooks:
    #!/usr/bin/env bash
    set -euo pipefail
    echo "Installing git hooks..."
    hooks_dir=$(git rev-parse --git-path hooks)
    mkdir -p "$hooks_dir"
    for hook in pre-commit pre-push; do
        printf '#!/bin/sh\nscript="$(git rev-parse --show-toplevel)/scripts/%s"\n%s\nexec "$script" "$@"\n' \
            "$hook" '[ -x "$script" ] || { echo "$script is missing or not executable; skip with --no-verify" >&2; exit 1; }' \
            > "$hooks_dir/$hook"
        chmod +x "$hooks_dir/$hook"
    done
    echo "Git hooks installed in $hooks_dir (pre-commit + pre-push)!"

# Tidy go modules
tidy:
    @echo "Tidying modules..."
    go mod tidy

# Download dependencies
deps:
    @echo "Downloading dependencies..."
    go mod download

# ── Site ──

# Build the marketing site and docs (mkdocs, custom theme in site/theme) into build/site.
site:
    @test -x .ignored/venv/bin/pip || python3 -m venv .ignored/venv
    @.ignored/venv/bin/pip install -q -r site/requirements.txt
    @npm ci --ignore-scripts --no-audit --no-fund --silent --prefix site
    .ignored/venv/bin/mkdocs build --strict -f site/mkdocs.yml

# Serve the marketing site and docs with live reload on http://127.0.0.1:8765.
site-serve:
    @test -x .ignored/venv/bin/pip || python3 -m venv .ignored/venv
    @.ignored/venv/bin/pip install -q -r site/requirements.txt
    @npm ci --ignore-scripts --no-audit --no-fund --silent --prefix site
    .ignored/venv/bin/mkdocs serve -f site/mkdocs.yml -a 127.0.0.1:8765
