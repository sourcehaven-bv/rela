package entity

import (
	"errors"
	"strconv"
	"strings"
)

// VersionRef identifies an entry on a face's history timeline.
type VersionRef struct {
	Ref     Ref
	Version int
}

func ParseVersionRef(raw string) (VersionRef, error) {
	i := strings.LastIndexByte(raw, '#')
	if i <= 0 {
		return VersionRef{}, errors.New("missing version coordinate")
	}
	ref, err := ParseRef(raw[:i])
	if err != nil {
		return VersionRef{}, err
	}
	n, err := strconv.ParseInt(raw[i+1:], 10, 32)
	if err != nil || n < 1 || strconv.FormatInt(n, 10) != raw[i+1:] {
		return VersionRef{}, errors.New("invalid version coordinate")
	}
	return VersionRef{Ref: ref, Version: int(n)}, nil
}

func (v VersionRef) String() string { return v.Ref.String() + "#" + strconv.Itoa(v.Version) }
