//go:build headless

package httpapi

// Headless reports whether this binary was built with the `headless` tag. See
// the non-headless declaration in headless.go.
const Headless = true
