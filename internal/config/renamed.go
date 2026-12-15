package config

import "github.com/Sourcehaven-BV/rela/internal/rootfs"

// ErrRenamedFile is [rootfs.ErrRenamedFile].
var ErrRenamedFile = rootfs.ErrRenamedFile

// RenamedFrom is [rootfs.RenamedFrom].
func RenamedFrom(name string) (string, bool) { return rootfs.RenamedFrom(name) }

// RenamedError is [rootfs.RenamedError].
func RenamedError(old, name string) error { return rootfs.RenamedError(old, name) }

// CheckRenamed is [rootfs.CheckRenamed].
func CheckRenamed(root, name string) error { return rootfs.CheckRenamed(root, name) }
