package entity

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
)

// ErrRowOpsShape reports a rows value that is not an object of property names
// to non-empty lists of row ops.
var ErrRowOpsShape = errors.New("invalid rows ops")

// DecodeRowOpsJSON decodes `{"<property>": [{"op", "key", "before",
// "values"}, ...]}` into [Patch.Rows]. Unknown op fields, trailing data,
// empty op lists and ops without "op" are errors, so a typo cannot drop a
// change silently. Whether an op can apply is judged by the manager.
func DecodeRowOpsJSON(data []byte) (map[string][]RowOp, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var out map[string][]RowOp
	if err := dec.Decode(&out); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrRowOpsShape, err)
	}
	if dec.More() {
		return nil, fmt.Errorf("%w: trailing data", ErrRowOpsShape)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: want an object of property names to op lists", ErrRowOpsShape)
	}
	for _, name := range slices.Sorted(maps.Keys(out)) {
		if len(out[name]) == 0 {
			return nil, fmt.Errorf("%w: %q: want a non-empty list of ops", ErrRowOpsShape, name)
		}
		for i, op := range out[name] {
			if op.Op == "" {
				return nil, fmt.Errorf("%w: %q op %d: field \"op\" is required", ErrRowOpsShape, name, i+1)
			}
		}
	}
	return out, nil
}
