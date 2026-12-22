// Package mutsweep runs mutation tests on a few security-critical packages and
// reports the code that no test guards.
//
// A mutation test changes one operator in the code and runs the tests. When
// they still pass, nothing guards that operator. The tool is gremlins
// (https://github.com/go-gremlins/gremlins), pinned with its
// hashes in gremlins/go.mod and go.sum.
//
// # What counts as unguarded
//
// Every mutant that is not killed, except one that does not compile: LIVED,
// NOT COVERED, and each status without a verdict, such as TIMED OUT. None of
// them may look like a pass.
//
// # Baseline
//
// baseline.json holds the unguarded mutants that were there before. It is a
// backlog, not a list of approved gaps, and a sweep reports only what is not in
// it. Add a test and run `just mutation-sweep-update` to shrink it. The
// update accepts every current finding, so check the added lines in the diff. A
// mutant that does not change behavior stays in it.
//
// An entry names the file, the function, the operator and the text of the
// source line, with a counter for equal lines. The gremlins id has only a
// counter per function, so after an edit it can point at other code. The counter
// for equal lines has the same weakness, but only within one function: a new
// unguarded line above an equal one that a test now covers takes over its entry.
//
// An entry that ends in "no verdict" timed out or failed. It does not cover the
// same mutant once the sweep shows that the tests miss it.
//
// # Limits
//
// A package with up to 5% of mutants that do not compile still gets a verdict;
// only their count shows. An entry for a mutant that lives also covers it when it
// is no longer covered. Renaming a file or function changes its keys, so a large
// rename needs an update with -allow-shrink.
//
// Only the tests of the package itself run, so a test in another package may
// guard a finding. Code behind the postgres and sqlite build tags is not
// mutated.
package mutsweep
