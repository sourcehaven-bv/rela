// Package localdir finds and creates rela projects in local folders, for a
// welcome screen.
package localdir

import "github.com/Sourcehaven-BV/rela/internal/localproject"

// IsProject reports whether dir is a rela project: a folder with a schema
// or a project database, or a .rela document.
func IsProject(dir string) bool { return localproject.IsProject(dir) }

// FindProjects returns the rela project folders under root.
func FindProjects(root string) []string { return localproject.FindProjects(root) }

// InitProject creates a minimal rela project in dir.
func InitProject(dir string) error { return localproject.InitProject(dir) }
