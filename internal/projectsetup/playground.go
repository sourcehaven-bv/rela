package projectsetup

import (
	"errors"
	"fmt"
	"os"
)

// Playground owns a fresh private directory until the sample writes succeed.
// It never discovers an existing project or reuses a caller-provided directory.
func Playground(name string, seed func(string, StarterExample) error) (string, error) {
	sample, ok := examples[name]
	if !ok {
		return "", fmt.Errorf("unknown playground template %q", name)
	}
	if seed == nil {
		return "", errors.New("playground needs a seed function")
	}
	dir, err := os.MkdirTemp("", "rela-playground-")
	if err != nil {
		return "", err
	}
	result, err := initializeStarter(dir, name, true)
	if err == nil {
		err = seed(result.Root, sample)
	}
	if err != nil {
		return "", errors.Join(err, os.RemoveAll(dir))
	}
	return result.Root, nil
}
