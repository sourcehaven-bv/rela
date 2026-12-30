//go:build !postgres && !memorybackend

package cli

func supportsPlayground() bool { return true }
