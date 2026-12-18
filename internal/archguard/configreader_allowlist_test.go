package archguard

// configReaderAllowlist pins the direct schema and policy reads (see
// configReads). It may only shrink: when the config pipeline gains its first
// step after the host (TKT-9N1H16M), each runtime reader moves to the
// pipeline result, and the entries that read the host's own files on
// purpose stay with that reason.
var configReaderAllowlist = map[string]allowed{
	"internal/appbuild/appbuild.go": {1, "readACLPolicy: the disk branch for builds without a " +
		"recipe-supplied loader; moves to the pipeline result with the first non-host step"},
	"internal/appbuild/projectfiles_sqlite.go": {1, "copies the host's schema files into the " +
		"database; it must read the host's own files, not a pipeline result"},
	"internal/cli/acl.go": {1, "acl audit reads the policy from disk; moves to readServices.Config"},
	"internal/cli/acl_whocan.go": {1, "acl who-can/can/map read the policy from disk; moves to " +
		"readServices.Config"},
	"internal/cli/classification.go": {1, "classification reads the schema before services exist; " +
		"moves to the config loader"},
	"internal/cli/migrate_diff.go": {1, "migrate diff loads a schema from a git tree, a historic " +
		"host file by design"},
	"internal/cli/validate.go": {1, "validate checks the host's realtime.yaml against acl.yaml " +
		"on disk; moves to the pipeline result"},
	"internal/cli/validate_flows.go": {1, "flow validate checks flows.yaml against acl.yaml on " +
		"disk; moves to the pipeline result"},
	"internal/docscli/docscli.go": {1, "rela-docs reads the policy for the roles matrix; moves " +
		"to the config loader"},
	"internal/docssite/server.go": {2, "rela-docs role index and role assignee read the policy " +
		"from disk; move to the config loader"},
	"internal/projectsetup/migrate.go": {1, "config syntax migration rewrites the host's own " +
		"files and must read them as written"},
}
