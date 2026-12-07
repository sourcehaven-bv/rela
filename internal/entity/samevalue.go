package entity

import (
	"bytes"
	"encoding/json"
	"reflect"
)

// SameValue reports whether two property values are equal, or encode to
// the same JSON, so an int and a float64 holding the same number are equal.
// It knows no property types: a decimal stored as "12.50" differs from
// "12.5" here, and a caller with the schema compares decimals itself.
func SameValue(a, b any) bool {
	if reflect.DeepEqual(a, b) {
		return true
	}
	ja, errA := json.Marshal(a)
	jb, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(ja, jb)
}
