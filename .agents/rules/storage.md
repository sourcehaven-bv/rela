---
paths:
  - "internal/store/**"
  - "internal/channels/filechannels/**"
  - "internal/piles/kvpiles/**"
  - "internal/lease/kvlease/**"
  - "internal/appbuild/**"
  - "internal/state/**"
  - "internal/userstate/**"
  - "internal/queryplan/**"
  - "internal/config/**"
  - "internal/rootfs/**"
  - "internal/httpapi/listpushdown.go"
  - "internal/httpapi/settings_service.go"
  - "internal/httpapi/logo_store.go"
  - "internal/httpapi/palette_service.go"
  - "internal/dataentryconfig/nextaction.go"
  - "internal/cli/db*.go"
  - "internal/cli/kong.go"
  - "pkg/relaserver/main.go"
---

# Storage backends

Rules when touching storage backends:

- **Use `internal/storage/rooted` for project-relative keys.** Wiring supplies
  a filesystem from `internal/storage/raw`. Only the latter accepts arbitrary
  host paths. Key validation checks path syntax and does not resolve symlinks.
  `just arch-lint` checks the import boundary and runs the filesystem guard
  in `internal/archguard`. The guard pins existing host path operations per
  file. Shrink the counts when migrating a caller. Reads from open streams
  and injected `io/fs.FS` handles remain available.
- **The file backends are the developer tier; do not build crash repair for
  them.** fsstore, filechannels, kvpiles and kvlease serve one developer whose
  project lives in git, and git is their recovery path. Users who need
  durability run sqlite or postgres, whose transactions already make a write
  all or nothing. So a file backend may leave a half-written operation behind
  after a crash. Keep its writes correct while the process runs, and keep its
  errors loud, but do not add journals, repair-on-open passes or crash-point
  tests to it. A review finding that asks for one is a won't-fix with this
  reason (RR-JH8JPTD, RR-9J0UYQ2). Durability work goes to the database
  backends.
- **The `postgres` build must not link bleve; the default build must not link
  pgx; no build but `sqlite` may link `modernc.org/sqlite`.** CI asserts each of
  these via `go list -deps` (the `postgres` job in `ci.yml`). Keep
  backend-specific imports inside the tagged recipe files.
- **`pgstore.New(db DBTX)` takes an injected pgx pool**, not a DSN. The postgres
  recipe builds one pool, runs `pgstore.Migrate`, and shares it between the
  store and the in-DB search backend. appbuild owns/closes the pool;
  `store.Close()` only tears down the watcher.
- **Build-agnostic wiring lives in `prepare`/`assemble`, never in a recipe.** A
  recipe may choose and order backend steps; if logic would be copy-pasted
  between recipes, it belongs in a shared helper. This is what keeps the three
  recipes from drifting (and where future per-backend audit/ACL variation goes).

  `prepare`'s result is the exported **`appbuild.SharedBase`** (TKT-P938T7): the
  tenant-independent half — validated config, options, parsed `acl.yaml`, loaded
  metamodel — with nothing derived from a store. Build one with `NewSharedBase`
  and call `base.Assemble(store, …)` once per store; `New`/ `Discover` are that
  path with a single store. **The split is NOT along the `Services` field
  list**: `acl.Declarative` is built FROM the store (it needs a store-backed
  `acl.Graph`), so the ACL _policy_ is shared while the _evaluator_ is per-store
  — same for `lua.ReadDeps`. Two invariants keep reuse safe, both pinned by
  tests in `sharedbase_test.go`: assembly must never mutate `meta` or
  `aclPolicy` (they are pointers handed to every assembled `Services`, so a
  write leaks across tenants), and `Services.Close` must tear down only the
  store, search closer and background services (the version sweep among them)
  it was assembled with — never anything shared, or evicting one tenant breaks
  its siblings.

- **The metamodel is read from disk on fs and postgres** — `schema.yaml`,
  `templates/` and operator-authored config generally stay on the filesystem;
  PostgreSQL backs entities/relations/attachments/search. A postgres
  deployment still needs a `--project` dir.

  **sqlite can carry the config in `rela.db`** (FEAT-UP14BT), so one file is a
  shippable app. The `project_files` table is a FALLBACK layer behind disk
  (`config.NewLayered(rootfs.New(root), configsql)`): a file on disk wins,
  because a project with both is one being edited. Every reader of operator
  files goes through that loader, never `os.ReadFile`: the schema and
  `acl.yaml` (`Config.projectConfig`), scripts (`lua.ReadDeps.Files`),
  `custom/` and `apps/` (`Services.ProjectFiles`), templates (`newTemplater`).
  The disk layer is `internal/rootfs`, which nests an `os.Root` per directory
  so a symlink cannot leave its directory; do not swap it for `FSLoader`.
  `.rela/secrets.yaml` is never stored in the database. `rela db load` /
  `rela db dump` and the desktop File menu move config and data in and out.

  The exception is **runtime-written state** (TKT-VC27L3): on the postgres build
  `state.KV` is database-backed (`pgstore.StateKV`, wired via `stateKVFor`), so
  the document render cache, user settings, the operator logo/theme and the
  CalDAV alias table live in the `state_kv` table rather than under `.rela/`.
  That is deliberate — `docs/postgres-backend.md` documents several rela-server
  processes against one database, and node-local state means an uploaded logo is
  served by exactly one of them. Rows sit in the store's schema, so
  schema-per-tenant scopes this state for free. **Key validation is the `state`
  package's job** (`state.ValidatedKV` wraps the backend at the wiring site):
  pgstore must not import `internal/state` (arch-lint forbids a store depending
  on an application package), so it stores whatever key it is handed and the
  wrapper enforces the same rules `rooted.FS` gives FSKV. Any new backend
  must pass `internal/state/statetest.RunAll`.

- **Multi-writer change feed** (TKT-WZYWM9). The postgres watcher delivers
  cross-process writes via PostgreSQL `LISTEN/NOTIFY`: each committed write does
  `pg_notify(rela_changed, '<origin>:<schema>:<kind>:<op>:<id>')` inside its
  transaction (so the 5 single-statement writes are wrapped in a tx); a listener
  goroutine (own connection, started in `Open`, stopped in `Close`) turns remote
  notifications into `store.Event`s on the in-process `Subscribe()` fan-out. Two
  payload fields do the routing, both filtered on receipt: a per-store random
  `originID` drops self-echoes (local writes are already emitted in-process),
  and the writing `schema` drops traffic from other schemas sharing the channel.
  NOTIFY is best-effort, so a `seq > watermark` catch-up (overlap window +
  idempotent re-snapshot; runs on connect/reconnect/safety-ticker, NOT per
  notification) recovers anything missed. **The channel is ONE constant
  (`rela_changed`), not one per schema** (TKT-9TOEBH): LISTEN is database-global
  _and_ needs a dedicated session, so a per-schema name would cost one
  permanently-held connection per schema — the term that does not shrink under
  pooling. Isolation lives in the payload instead. What is **not** shared is the
  catch-up: `rela_seq` is per-schema and the catch-up query is unqualified SQL,
  so priming/catch-up stay bound to each store's own pool — do not "simplify"
  them onto a shared connection. If the listener can't connect, the store
  degrades with a warning (local events still work). Exact ordering (xid8 +
  `pg_snapshot_xmin`) is the documented upgrade, not built. The data-entry SSE
  feed consumes this via `sseHandler.startStoreEventBridge` (entity events only).
  fsstore/memstore stay in-process single-writer by nature.

- DSN is read from the `RELA_DATABASE_URL` env var **only** — there is no
  `--database-url` flag, so the credential never lands in `ps`/shell history.
  `appbuild.Discover` reads the env into `appbuild.Config.DatabaseURL`; the `db`
  commands read the env directly. Don't add a DSN flag.
- **Derived static-query indexes are all-or-nothing desired state.** The
  PostgreSQL and SQLite reconcilers own only `rela_derived_query__*` /
  `rela_derived_list__*` and derive those indexes from validated static
  dashboard/next-action/list shapes (`appbuild.staticIndexSpecs`, shared by
  both). Never
  reconcile a partial set after an `app.yaml` read/parse/validation
  failure: an absent desired object means DROP, so partial input is destructive.
  Runtime/ad-hoc queries never issue DDL. Pushdown and index inference must use
  the same `internal/queryplan` eligibility decision, and an EXPLAIN test must
  prove each newly supported SQL shape actually uses its generated index, on
  both backends (`EXPLAIN QUERY PLAN` on sqlite). SQLite matches an expression
  index only when the query spells the expression identically, so its DDL is
  built with the query builder's own helpers (`sqlitestore/derivedschema.go`). A
  next-action `condition:` participates on both sides: its store-safe scalar
  equalities (`entity.x == 'lit'`, `entity.x == current_user.id`,
  `is_current_user(entity.x)`) are pushed with the query and derive columns of
  the SAME composite index; `has_current_user(list)` is pushed as a non-scalar
  `PropEqual` (jsonb containment) and deliberately derives no index, since the
  btree over `->>` does not serve it — a GIN shape would need its own EXPLAIN
  test first.
- **Every live row carries its reconciliation element** (TKT-1G2XR1R):
  `element_hash` and the limbs `element_fp0..3` on `entities` and `relations`
  (pg migration 0042, sqlite v34 and `elementDDL`). A new write path must set
  them in the write statement from the row as it reads back, or fill them in the
  same transaction (`fillEntityElements` / `fillRelationElements`). A trigger
  clears the element when a hashed column changes and the element does not, so
  a missed path leaves NULL, never a stale value; the version sweep heals NULL
  rows. The address is an expression index, not a column: a range query must
  spell `entityAddressSQL` / `relationAddressSQL` exactly. fsstore and memstore
  store nothing and compute elements on read. `storetest.RunElementTests`
  (`Capabilities.StoredElements`) pins the columns after every write kind.
- **Element ranges are read through a gated reader, never summed by hand**
  (TKT-IQU106C). `pgstore.NewElementRanges`, `sqlitestore.NewElementRanges` and
  `elementnaive.New` (fsstore, memstore) answer `RangeFingerprint` and
  `ListRange` for a `store.ElementScope`, in one statement on the SQL backends.
  The row gate applies before the sum; a relation counts only when both
  endpoints pass the gate; a row folds its stored hash only when no hidden
  field of the reader holds a value on it, decided per row (in SQL on the
  database backends, in Go in elementnaive and in sqlite's fallback for names
  its builder cannot render), and is otherwise counted as pending. The scope must come from the reader's bound
  ACL request: `internal/archguard/elementrange_test.go` pins every caller
  outside `internal/store`. Never cache a sum across principals.
  `storetest.RunElementRangeTests` pins every backend and
  `RunElementRangeDifferential` compares the SQL backends with elementnaive.
  `visibility.Elements` (TKT-N1KNNZU) is the one gated caller: it folds stored
  hashes only for a type on which the reader hides nothing, and recomputes
  every row of any other type from its redacted row, so neither its cost nor
  its refusals depend on which rows hold a hidden value.
- **Migrations** are embedded SQL (`pgstore/migrations/*.sql`), applied by
  `pgstore.Migrate` in one transaction under a `pg_advisory_xact_lock`
  (concurrent-start safe; forward-only). Auto-applied on first store open; also
  runnable explicitly via the postgres-build `rela db migrate` /
  `rela db status` commands (`pgstore.Status` is the read-only version check).
  `rela db` errors clearly in non-postgres builds.
- A new `store.Store` implementation must pass `internal/store/storetest`
  (`RunAll` + the fuzz functions). pgstore's suite is DB-gated on
  `RELA_TEST_DATABASE_URL` (skips when unset). Run it with `just test-postgres`.
