// Package document recognizes rela documents: a project in one .rela file.
// Documents need the sqlite build; [Supported] says whether this build has
// it. Creating a document and moving config and data between it and plain
// files needs the project services, so the host's composition root does
// that.
package document

import (
	"github.com/Sourcehaven-BV/rela/internal/localproject"
)

// ErrInUse is returned when another window or process holds the project.
var ErrInUse = localproject.ErrInUse

// Supported reports whether this build can open .rela documents.
func Supported() bool { return localproject.DocumentsSupported() }

// IsDocument reports whether path is a .rela document.
func IsDocument(path string) bool { return localproject.IsDocument(path) }

// Name is the name of the document at path, for titles and menus.
func Name(path string) string { return localproject.DocumentName(path) }
