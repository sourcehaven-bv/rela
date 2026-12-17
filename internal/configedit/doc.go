// Package configedit edits a project's configuration files (schema.yaml,
// app.yaml and the triggers of flows.yaml) on behalf of the in-app Configure
// space (TKT-F5NGMG).
//
// The browser edits the files as plain trees ([configtree.Map]) and sends the
// whole edited tree back. This package checks the edit with
// [configtree.CheckEdit] and merges it back into the file's YAML syntax tree,
// so comments and untouched lines stay as the author wrote them.
package configedit
