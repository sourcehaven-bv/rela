// Package agentrules holds the guard test for the path-scoped agent rules in
// .agents/rules. Each rule file names the files it applies to in a `paths:`
// frontmatter list, and the AI coding agent loads the rule when one of them is read
// or edited. A glob that matches nothing unloads the rule without any error,
// so the test fails instead.
package agentrules
