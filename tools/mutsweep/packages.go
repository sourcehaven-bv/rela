package mutsweep

// Packages are the packages a sweep covers by default: they decide who may read
// and write what. The matrix in .github/workflows/mutation-sweep.yml lists them
// too.
var Packages = []string{"internal/acl", "internal/visibility", "internal/predicate"}
