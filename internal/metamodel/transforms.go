package metamodel

import (
	"errors"
	"fmt"
	"mime"
	"path"
	"slices"
	"strings"
)

// transformFormatMarkdown is the only supported transform input format in v1.
// Kept as a local constant (rather than importing internal/transform) so the
// dependency stays one-way: transform imports metamodel, not the reverse.
const transformFormatMarkdown = "markdown"

// validateTransforms checks the top-level `transforms:` registry. Every entry
// must have a non-empty command, an input `from` of "markdown", and a
// well-formed `produces` media type (RR-VYTL35: the value is echoed into the
// export response Content-Type, so a malformed or CRLF-bearing value would be a
// header-injection vector). A bad entry fails the whole metamodel load so a
// broken registry can never half-work at request time.
//
// It also CANONICALIZES: an empty `from` is written back as "markdown", so
// downstream consumers (the transform registry projection, the engine) read the
// resolved value and never re-default it.
func validateTransforms(m *Metamodel) []string {
	var errs []string

	// Deterministic order so error output is stable.
	names := make([]string, 0, len(m.Transforms))
	for name := range m.Transforms {
		names = append(names, name)
	}
	slices.Sort(names)

	for _, name := range names {
		def := m.Transforms[name]
		if strings.TrimSpace(name) == "" {
			errs = append(errs, "transform has an empty name")
			continue
		}

		if def.From == "" {
			def.From = transformFormatMarkdown // canonicalize; markdown is the only value today
			m.Transforms[name] = def
		}
		if def.From != transformFormatMarkdown {
			errs = append(errs, fmt.Sprintf(
				"transform %q: unsupported from: %q (only %q is supported)", name, def.From, transformFormatMarkdown))
		}

		if len(def.Command) == 0 {
			errs = append(errs, fmt.Sprintf("transform %q: command is required", name))
		} else if strings.TrimSpace(def.Command[0]) == "" {
			errs = append(errs, fmt.Sprintf("transform %q: command[0] (the binary) is empty", name))
		}

		errs = append(errs, validateTransformSandbox(name, &def)...)
		m.Transforms[name] = def

		if def.Produces == "" {
			errs = append(errs, fmt.Sprintf("transform %q: produces (content-type) is required", name))
		} else if err := validateMediaType(def.Produces); err != nil {
			errs = append(errs, fmt.Sprintf("transform %q: invalid produces %q: %v", name, def.Produces, err))
		}
	}

	return errs
}

// validateTransformSandbox checks and canonicalizes def's sandbox.read
// entries, and the use of the {project} placeholder in its command.
func validateTransformSandbox(name string, def *TransformDef) []string {
	var errs []string
	read := make([]string, 0, len(def.Sandbox.Read))
	for _, p := range def.Sandbox.Read {
		clean, err := CheckTransformReadPath(p)
		if err != nil {
			errs = append(errs, fmt.Sprintf("transform %q: sandbox.read %q: %v", name, p, err))
			continue
		}
		read = append(read, clean)
	}
	if len(def.Sandbox.Read) > 0 {
		def.Sandbox.Read = read
	}
	usesProject := slices.ContainsFunc(def.Command, func(a string) bool {
		return strings.Contains(a, TransformProjectPlaceholder)
	})
	switch {
	case len(def.Command) > 0 && strings.Contains(def.Command[0], TransformProjectPlaceholder):
		errs = append(errs, fmt.Sprintf(
			"transform %q: command[0] may not use %s; run an installed binary", name, TransformProjectPlaceholder))
	case usesProject && len(def.Sandbox.Read) == 0:
		errs = append(errs, fmt.Sprintf(
			"transform %q: command uses %s but sandbox.read lists no path", name, TransformProjectPlaceholder))
	}
	return errs
}

// TransformProjectPlaceholder is replaced in a transform's command by the
// project directory. It may appear inside an argument.
const TransformProjectPlaceholder = "{project}"

// TransformReadRoot is the one project directory a transform's sandbox.read
// may name paths under. An allowlist rather than a list of data directories
// to avoid: a path a converter can read is readable by every entity writer,
// and a new data directory must never become readable by default.
const TransformReadRoot = "templates"

// CheckTransformReadPath validates one sandbox.read entry and returns it in
// canonical form: a relative, slash-separated path under [TransformReadRoot]
// with no "..", no empty segment and no segment starting with ".".
func CheckTransformReadPath(p string) (string, error) {
	if p == "" || strings.ContainsAny(p, "\\\x00") {
		return "", errors.New("must be a non-empty slash-separated path")
	}
	if path.IsAbs(p) {
		return "", errors.New("must be relative to the project directory")
	}
	segs := strings.Split(strings.TrimSuffix(p, "/"), "/")
	for _, seg := range segs {
		if seg == "" || seg == "." || seg == ".." || strings.HasPrefix(seg, ".") {
			return "", errors.New(`may not contain "..", "." or empty segments, or names starting with "."`)
		}
	}
	if len(segs) < 2 || segs[0] != TransformReadRoot {
		return "", fmt.Errorf("must lie under %s/", TransformReadRoot)
	}
	return path.Join(segs...), nil
}

// validateMediaType rejects malformed media types and any control character
// (notably CR/LF, which would break out of the Content-Type header).
func validateMediaType(v string) error {
	if strings.ContainsAny(v, "\r\n") {
		return errors.New("contains a newline")
	}
	for _, r := range v {
		if r < 0x20 || r == 0x7f {
			return errors.New("contains a control character")
		}
	}
	if _, _, err := mime.ParseMediaType(v); err != nil {
		return err
	}
	return nil
}
