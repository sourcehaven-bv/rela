# rela project justfile

# Variables
build_dir := "bin"
# Keep these in sync with .github/workflows/ci.yml (lint and arch-lint jobs).
golangci_lint_version := "v2.11.4"
go_arch_lint_version := "v1.15.0"
# Each golangci-lint run type-checks the whole module and can use GBs of RAM.
# GOMEMLIMIT makes Go free memory sooner; --allow-serial-runners makes a second
# run wait for the first instead of overlapping with it.
golangci_lint := "GOMEMLIMIT=${GOMEMLIMIT:-1500MiB} golangci-lint run --allow-serial-runners"
go_packages := "$(go list ./... | grep -v /frontend/node_modules/)"

# Default recipe
default: lint test build

# ── Build ──

# Build the CLI binary
build-cli:
    @echo "Building rela CLI..."
    @mkdir -p {{build_dir}}
    CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o {{build_dir}}/rela ./cmd/rela

# Build the data entry server (includes Vue frontend)
build-server: build-frontend
    @echo "Building rela-server..."
    @mkdir -p {{build_dir}}
    CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o {{build_dir}}/rela-server ./cmd/rela-server

# Build rela-halyard: rela's server with the Halyard UI and its web client
build-halyard: build-halyard-web
    @echo "Building rela-halyard..."
    @mkdir -p {{build_dir}}
    CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o {{build_dir}}/rela-halyard ./cmd/rela-halyard

# Build rela-server embedding the E2E (development-mode) frontend, so
# DEV-guarded test hooks are available to the E2E suite (issue #890).
build-server-e2e: build-frontend-e2e
    @echo "Building rela-server (E2E frontend)..."
    @mkdir -p {{build_dir}}
    CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o {{build_dir}}/rela-server ./cmd/rela-server

# Build rela-server with call tracing injected via a build overlay (tools/seqtrace/README.md)
seqtrace-build tags="": build-frontend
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

# Run e2e specs against a call-traced server and draw each SPA request from component to store (tools/seqtrace/README.md)
seqtrace-e2e *specs: install-frontend
    cd frontend && RELA_SEQTRACE=1 npm run build:e2e
    go run ./tools/seqtrace/cmd/seqtrace overlay -out .ignored/seqtrace-e2e/overlay
    go build -overlay .ignored/seqtrace-e2e/overlay/overlay.json -o .ignored/seqtrace-e2e/rela-server ./cmd/rela-server
    rm -rf .ignored/seqtrace-e2e/raw
    -cd e2e && RELA_E2E_SERVER_BINARY=../.ignored/seqtrace-e2e/rela-server RELA_E2E_SEQTRACE=../.ignored/seqtrace-e2e/raw npx playwright test {{specs}}
    go run ./tools/seqtrace/cmd/seqtrace stitch -in .ignored/seqtrace-e2e/raw -out .ignored/seqtrace-e2e/diagrams -keep "$(tools/seqtrace/guards.sh)"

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
    # SPA requests stitched to their server traces by `just seqtrace-e2e`.
    if [ -f .ignored/seqtrace-e2e/diagrams/steps.json ]; then args+=(-steps .ignored/seqtrace-e2e/diagrams/steps.json); fi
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

# Build the desktop app
build-desktop: build-frontend
    @echo "Building rela-desktop..."
    @mkdir -p {{build_dir}}
    CGO_ENABLED=1 CGO_LDFLAGS="-framework UniformTypeIdentifiers" go build -tags production,sqlite -trimpath -ldflags "-s -w" -o {{build_dir}}/rela-desktop ./cmd/rela-desktop

# Build and install the desktop app into /Applications
[macos]
install-desktop: build-desktop
    #!/usr/bin/env bash
    # Assembles the same .app bundle the release workflow builds — binary +
    # .icns + Info.plist, ad-hoc signed — then registers it with Launch
    # Services so .rela bundles open with it. Ad-hoc signing (-s -) matches
    # CI: enough to run locally, but NOT enough for native notifications,
    # which need a real Developer ID.
    set -euo pipefail
    APP="/Applications/Rela Desktop.app"
    if pgrep -f "Rela Desktop.app" >/dev/null 2>&1; then
        echo "Quitting the running Rela Desktop..."
        osascript -e 'quit app "Rela Desktop"' 2>/dev/null || killall rela-desktop 2>/dev/null || true
        sleep 2
    fi
    echo "Installing to $APP..."
    rm -rf "$APP"
    mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
    cp {{build_dir}}/rela-desktop "$APP/Contents/MacOS/rela-desktop"
    cp build/package/macos/rela-desktop.icns "$APP/Contents/Resources/"
    sed "s/VERSION_PLACEHOLDER/dev/g" build/package/macos/Info.plist > "$APP/Contents/Info.plist"
    codesign --force --deep -s - "$APP"
    /System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister -f "$APP"
    touch "$APP"
    echo "Installed. Open from /Applications, or: open -a 'Rela Desktop'"

# Build and install the desktop app into LOCALAPPDATA
[windows]
install-desktop: build-frontend
    #!/usr/bin/env bash
    # Windows needs no CGO (Wails v3 defaults CGO_ENABLED=0 there) and has no
    # bundle format, so this does not reuse build-desktop's macOS-only flags.
    set -euo pipefail
    DEST="${LOCALAPPDATA:-$HOME/AppData/Local}/Rela Desktop"
    echo "Installing to $DEST..."
    mkdir -p "$DEST"
    CGO_ENABLED=0 go build -tags production,sqlite -trimpath -ldflags "-s -w" \
        -o "$DEST/rela-desktop.exe" ./cmd/rela-desktop
    echo "Installed to $DEST/rela-desktop.exe"
    echo "File associations need the MSI (build/package/windows/rela-desktop.wxs)."

# Desktop builds target macOS and Windows only
[linux]
install-desktop:
    @echo "Linux is not a desktop target — see .github/workflows/release.yml." && exit 1

# Build the desktop app with debug/devtools support for E2E testing
build-desktop-debug: build-frontend
    @echo "Building rela-desktop (debug)..."
    @mkdir -p {{build_dir}}
    CGO_ENABLED=1 CGO_LDFLAGS="-framework UniformTypeIdentifiers" go build -tags sqlite -o {{build_dir}}/rela-desktop ./cmd/rela-desktop

# Build the PostgreSQL-backed CLI binary (rela-postgres)
build-cli-postgres:
    @echo "Building rela-postgres CLI..."
    @mkdir -p {{build_dir}}
    CGO_ENABLED=0 go build -tags postgres -trimpath -ldflags "-s -w" -o {{build_dir}}/rela-postgres ./cmd/rela

# Build the PostgreSQL-backed data entry server (rela-server-postgres)
build-server-postgres: build-frontend
    @echo "Building rela-server-postgres..."
    @mkdir -p {{build_dir}}
    CGO_ENABLED=0 go build -tags postgres -trimpath -ldflags "-s -w" -o {{build_dir}}/rela-server-postgres ./cmd/rela-server

# Build the SQLite-backed CLI binary (rela-sqlite)
build-cli-sqlite:
    @echo "Building rela-sqlite CLI..."
    @mkdir -p {{build_dir}}
    CGO_ENABLED=0 go build -tags sqlite -trimpath -ldflags "-s -w" -o {{build_dir}}/rela-sqlite ./cmd/rela

# Build the SQLite-backed data entry server (rela-server-sqlite)
build-server-sqlite: build-frontend
    @echo "Building rela-server-sqlite..."
    @mkdir -p {{build_dir}}
    CGO_ENABLED=0 go build -tags sqlite -trimpath -ldflags "-s -w" -o {{build_dir}}/rela-server-sqlite ./cmd/rela-server

# Build the headless SQLite server (API + MCP, no web UI). Needs no frontend build.
build-server-headless-sqlite:
    @echo "Building rela-server-headless-sqlite..."
    @mkdir -p {{build_dir}}
    CGO_ENABLED=0 go build -tags sqlite,headless -trimpath -ldflags "-s -w" -o {{build_dir}}/rela-server-headless-sqlite ./cmd/rela-server

# Vet and test the headless tag, as the CI "Headless Server" job does.
test-headless:
    go vet -tags headless $(go list ./... | grep -v -E '/cmd/rela-desktop$')
    go test -tags headless -run 'Headless' ./internal/httpapi/ ./internal/dataentry/ ./pkg/relaserver/

# Build the headless PostgreSQL server (API + MCP, no web UI). Needs no frontend build.
build-server-headless-postgres:
    @echo "Building rela-server-headless-postgres..."
    @mkdir -p {{build_dir}}
    CGO_ENABLED=0 go build -tags postgres,headless -trimpath -ldflags "-s -w" -o {{build_dir}}/rela-server-headless-postgres ./cmd/rela-server

# Build the docs CLI (rela-docs). Embeds the Vue frontend: screenshot{}
# islands drive the data-entry SPA in a headless browser. This is the only
# binary that links chromedp — kept out of rela / rela-server on purpose.
build-docs: build-frontend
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
build-docs-postgres: build-frontend
    @echo "Building rela-docs-postgres..."
    @mkdir -p {{build_dir}}
    CGO_ENABLED=0 go build -tags postgres -trimpath -ldflags "-s -w" -o {{build_dir}}/rela-docs-postgres ./cmd/rela-docs

# Build all binaries
build: build-cli build-server build-docs build-desktop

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
test-postgres:
    @echo "Running postgres-tagged tests (needs RELA_TEST_DATABASE_URL)..."
    go test -race -tags postgres ./internal/store/pgstore/... ./internal/jobs/...
    go test -race -tags postgres -run 'TestConcurrency_|TestFamilyDelete_|TestFamilyRename_' ./internal/entitymanager/
    go test -race -tags postgres -run 'TestWebhookConflict' ./internal/httpapi/
    go test -race -tags postgres ./internal/tenant/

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

# Install E2E test dependencies
e2e-install:
    @echo "Installing E2E test dependencies..."
    cd e2e && npm install
    cd e2e && npx playwright install chromium

# Run E2E tests (tests data entry UI via rela-server)
e2e: build-server-e2e
    @echo "Running E2E tests..."
    cd e2e && npm test

# Compare the SPA's fake API with rela-server on the memory store
# (frontend/contract). Always rebuilds, so the test never runs a stale server.
contract-fake: build-frontend
    @mkdir -p {{build_dir}}
    go build -tags memorybackend -o {{build_dir}}/rela-server-memory ./cmd/rela-server
    cd frontend && RELA_CONTRACT_SERVER=../{{build_dir}}/rela-server-memory npm run contract

# Run E2E tests in headed mode (visible browser)
e2e-headed: build-server-e2e
    @echo "Running E2E tests (headed)..."
    cd e2e && npm run test:headed

# Run E2E tests with Playwright UI
e2e-ui: build-server-e2e
    @echo "Running E2E tests with Playwright UI..."
    cd e2e && npm run test:ui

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
# cross-package + postgres-tagged + e2e), or explicitly dismissed with a reasoned
# // coverage-ignore. This is a FLOOR, not a quality gate — see scripts/reachability.sh.
# Report-only for now (no threshold): establishes the honest baseline. Set
# RUN_E2E=1 / RELA_TEST_DATABASE_URL to include those legs.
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
    # headless: the run drives the API only, so no SPA build is needed.
    go build -tags postgres,headless -o "$bin/rela-server-postgres" ./cmd/rela-server || exit 2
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
    {{golangci_lint}} --build-tags headless ./internal/httpapi/... ./internal/dataentry/... ./pkg/relaserver/... ./cmd/rela-server/...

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
# ratchet those down over time (TKT-N0IKN9). Keep plimsoll_version in sync
# with the install pin in .github/workflows/ci.yml.
plimsoll_version := "v0.2.0"
plimsoll:
    @echo "Checking type load lines (god-object lint)..."
    go run github.com/sourcehaven-bv/plimsoll/cmd/plimsoll@{{plimsoll_version}} ./...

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

# Build the worlds manual WITH screenshots and open it as HTML for visual
# inspection. This is the "did the UI actually render what the prose claims"
# loop: every assertion in the manual has already passed by the time you see
# the page, so what you are inspecting is the part a machine cannot check —
# whether the figures are legible and show what their captions say.
#
# Needs a built frontend (the screenshots drive the real SPA) and Chrome.
# Output lands in .ignored/ because the PNGs are not byte-reproducible and
# nothing here is committed.
#
# `just docs-visual open=1` also opens it in the default browser.
docs-visual open="0": build-docs build-frontend
    #!/usr/bin/env bash
    set -euo pipefail
    # The worlds manual documents version history, which only pgstore
    # implements — so this fs target cannot build it and says so up front
    # rather than creating an output directory it will never fill. Building
    # anyway would either fail halfway or publish a "history is not available"
    # screenshot under prose describing a populated timeline.
    echo "The worlds manual needs the postgres backend (version history)." >&2
    echo "" >&2
    echo "  RELA_DATABASE_URL='postgres:///rela_docs?host=/tmp' just docs-visual-postgres" >&2
    exit 1

# Render the worlds manual against POSTGRES, so the History section captures a
# real, populated version timeline instead of "not available for this
# deployment".
#
# Requires RELA_DATABASE_URL (env-only by design — there is deliberately no
# DSN flag, so the credential never lands in `ps` or shell history). The
# database only needs to be reachable and writable: the manual's fixture goes
# into a private scratch schema that is created for the build and dropped
# after it.
#
# The sweep cadence overrides are what make the History figures possible in a
# docs build at all. On postgres, create/update versions are captured by a
# DEBOUNCED reconciliation sweep whose defaults are 5m idle / 5m interval —
# entirely right for production and far longer than any build. Lowering them
# does not fake anything: the same sweep does the same capture, just sooner.
# The capture then WAITS on the history API reporting the rows the manual
# claims, so the figure cannot be photographed early.
docs-visual-postgres open="0": build-docs-postgres build-frontend
    #!/usr/bin/env bash
    set -euo pipefail
    if [ -z "${RELA_DATABASE_URL:-}" ]; then
        echo "RELA_DATABASE_URL is not set." >&2
        echo "" >&2
        echo "The postgres manual build needs a database to create its scratch" >&2
        echo "schema in. Example:" >&2
        echo "" >&2
        echo "  RELA_DATABASE_URL='postgres:///rela_docs?host=/tmp' just docs-visual-postgres" >&2
        exit 1
    fi
    out=".ignored/worlds-manual-postgres"
    mkdir -p "$out"
    echo "Building the worlds manual against postgres (with screenshots)..."
    RELA_VERSION_SWEEP_INTERVAL=500ms \
    RELA_VERSION_SWEEP_IDLE=200ms \
    RELA_VERSION_SWEEP_MAX_STALENESS=2s \
    ./bin/rela-docs-postgres build prototypes/worlds/manual/worlds-manual.md \
        --project prototypes/worlds/project \
        --out "$out/worlds-manual.md"
    if command -v pandoc >/dev/null 2>&1; then
        python3 scripts/manual-html.py "$out/worlds-manual.md" "$out/worlds-manual.html"
        if [ "{{open}}" != "0" ]; then open "$out/worlds-manual.html"; fi
    else
        echo "✓ $out/worlds-manual.md (install pandoc for the HTML render)"
    fi

# Regenerate the example operator handbook (docs/examples/) from the demo
# project by building its rela-docs manual. Kept OUT of `docs`/`docs-check`:
# it needs the rela-docs binary (frontend + Chrome for the screenshot) and the
# PNG is not byte-reproducible, so the committed output is the source of truth
# and this is an opt-in, run-when-you-change-the-manual target.
docs-example: build-docs
    @echo "Building the example ticket-tracker handbook..."
    ./bin/rela-docs build prototypes/data-entry/manual/tickets-manual.md \
        --project prototypes/data-entry/project \
        --out docs/examples/ticket-tracker-manual.md
    @echo "✓ Wrote docs/examples/ticket-tracker-manual.md (+ ticket-form.png)"

# Regenerate the tutorials built with rela-docs (docs/tutorials/), with their
# diagrams and screenshots. Opt-in like docs-example: it needs the rela-docs
# binary and Chrome, and the PNGs are not byte-reproducible.
docs-tutorials: build-docs
    ./bin/rela-docs build tutorials/record-collection/manual.md \
        --project tutorials/record-collection/project \
        --out docs/tutorials/record-collection-tutorial.md
    ./bin/rela-docs build tutorials/project-management/manual.md \
        --project tutorials/project-management/project \
        --out docs/tutorials/project-management-tutorial.md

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
    @echo "Installing golangci-lint {{golangci_lint_version}} (same install path as CI)..."
    go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@{{golangci_lint_version}}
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

# ── Icons ──

# Source SVG and output directories
logo_svg := "build/package/logo.svg"
icon_tmp := "build/package/.icon-tmp"

# Generate all app icons from logo.svg (requires rsvg-convert, imagemagick, iconutil)
icons: _icon-pngs _icon-icns _icon-ico _icon-linux
    @rm -rf {{icon_tmp}}
    @echo "All icons generated. Review changes with 'git diff' and commit."

# Generate intermediate PNGs at all required sizes
_icon-pngs:
    @mkdir -p {{icon_tmp}}
    @echo "Generating PNGs from {{logo_svg}}..."
    @for size in 16 32 48 64 128 256 512 1024; do \
        rsvg-convert -w $size -h $size -b '#031b75' {{logo_svg}} -o {{icon_tmp}}/icon_${size}.png; \
    done

# Generate the macOS icon art: a rounded-rect ("squircle") on transparent
# margin. macOS draws app icons inside its own grid, so full-bleed art gets
# inset again and reads as a small square inside a larger one. Apple's grid
# puts a rounded-rect at 824/1024 of the canvas, so the art is scaled to ~80%
# and centred, with the remaining ~10% each side left transparent.
#
# Windows and Linux want full-bleed art and keep using the _icon-pngs output.
_icon-macos-pngs: _icon-pngs
    @echo "Generating macOS squircle PNGs..."
    @for size in 16 32 64 128 256 512 1024; do \
        inner=$(( size * 824 / 1024 )); \
        radius=$(( inner * 2237 / 10000 )); \
        magick {{icon_tmp}}/icon_${size}.png -alpha set -resize ${inner}x${inner}! \
            {{icon_tmp}}/art_${size}.png; \
        magick -size ${inner}x${inner} xc:none -fill white \
            -draw "roundrectangle 0,0,$((inner-1)),$((inner-1)),${radius},${radius}" \
            {{icon_tmp}}/mask_${size}.png; \
        magick {{icon_tmp}}/art_${size}.png {{icon_tmp}}/mask_${size}.png \
            -alpha set -compose DstIn -composite \
            -compose Over \
            -background none -gravity center -extent ${size}x${size} \
            {{icon_tmp}}/mac_${size}.png; \
    done

# Generate macOS .icns (requires macOS iconutil)
_icon-icns: _icon-macos-pngs
    @echo "Generating macOS .icns..."
    @mkdir -p {{icon_tmp}}/rela-desktop.iconset
    @cp {{icon_tmp}}/mac_16.png   {{icon_tmp}}/rela-desktop.iconset/icon_16x16.png
    @cp {{icon_tmp}}/mac_32.png   {{icon_tmp}}/rela-desktop.iconset/icon_16x16@2x.png
    @cp {{icon_tmp}}/mac_32.png   {{icon_tmp}}/rela-desktop.iconset/icon_32x32.png
    @cp {{icon_tmp}}/mac_64.png   {{icon_tmp}}/rela-desktop.iconset/icon_32x32@2x.png
    @cp {{icon_tmp}}/mac_128.png  {{icon_tmp}}/rela-desktop.iconset/icon_128x128.png
    @cp {{icon_tmp}}/mac_256.png  {{icon_tmp}}/rela-desktop.iconset/icon_128x128@2x.png
    @cp {{icon_tmp}}/mac_256.png  {{icon_tmp}}/rela-desktop.iconset/icon_256x256.png
    @cp {{icon_tmp}}/mac_512.png  {{icon_tmp}}/rela-desktop.iconset/icon_256x256@2x.png
    @cp {{icon_tmp}}/mac_512.png  {{icon_tmp}}/rela-desktop.iconset/icon_512x512.png
    @cp {{icon_tmp}}/mac_1024.png {{icon_tmp}}/rela-desktop.iconset/icon_512x512@2x.png
    @iconutil -c icns {{icon_tmp}}/rela-desktop.iconset -o build/package/macos/rela-desktop.icns

# Generate Windows .ico (requires imagemagick)
_icon-ico: _icon-pngs
    @echo "Generating Windows .ico..."
    @magick {{icon_tmp}}/icon_16.png {{icon_tmp}}/icon_32.png {{icon_tmp}}/icon_48.png \
            {{icon_tmp}}/icon_64.png {{icon_tmp}}/icon_128.png {{icon_tmp}}/icon_256.png \
            build/package/windows/rela-desktop.ico

# Generate Linux PNGs
_icon-linux: _icon-pngs
    @echo "Generating Linux PNGs..."
    @cp {{icon_tmp}}/icon_256.png build/package/linux/rela-desktop.png
    @cp {{icon_tmp}}/icon_512.png build/package/linux/rela-desktop-512.png

# ── Dev Server ──

# Run the data entry server for development (ticketing example)
[no-exit-message]
dev project="prototypes/data-entry/project" port="8080":
    go run ./cmd/rela-server -project {{project}} -port {{port}}

# Run the catalog example
[no-exit-message]
dev-catalog port="8282":
    go run ./cmd/rela-server -project prototypes/data-entry/catalog -port {{port}}

# ── Frontend Dev ──

# Run Vue dev server with hot-reloading (requires Go server running on :8080)
[no-exit-message]
dev-frontend:
    cd frontend && npm run dev

# Install frontend dependencies
install-frontend:
    cd frontend && npm install

# Build Vue frontend for production
build-frontend: install-frontend
    cd frontend && npm run build

# Build Vue frontend in development mode for E2E. This bundle has
# import.meta.env.DEV === true, so DEV-guarded test hooks (e.g. the
# backtick-autocomplete delay knob, issue #890) compile in. Production
# builds use `build-frontend`, which strips them.
build-frontend-e2e: install-frontend
    cd frontend && npm run build:e2e

# Install the Halyard web client's dependencies from its lockfile
install-halyard-web:
    cd internal/halyardui/web && npm ci

# Build the Halyard web client into internal/halyardui/web/dist (embedded by rela-halyard)
build-halyard-web: install-halyard-web
    cd internal/halyardui/web && npm run build

# Type-check and unit-test the Halyard web client
check-halyard-web: install-halyard-web
    cd internal/halyardui/web && npm run typecheck && npm run test:run

# Type-check Vue frontend
typecheck-frontend:
    cd frontend && npm run typecheck

# Lint Vue frontend
lint-frontend:
    cd frontend && npm run lint && npm run lint:comments

# Build the marketing site and docs (mkdocs, custom theme in site/theme) into build/site.
site:
    @test -x .ignored/venv/bin/pip || python3 -m venv .ignored/venv
    @.ignored/venv/bin/pip install -q -r site/requirements.txt
    .ignored/venv/bin/mkdocs build --strict -f site/mkdocs.yml

# Serve the marketing site and docs with live reload on http://127.0.0.1:8765.
site-serve:
    @test -x .ignored/venv/bin/pip || python3 -m venv .ignored/venv
    @.ignored/venv/bin/pip install -q -r site/requirements.txt
    .ignored/venv/bin/mkdocs serve -f site/mkdocs.yml -a 127.0.0.1:8765
