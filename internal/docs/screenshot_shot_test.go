package docs

import (
	"reflect"
	"testing"

	"github.com/Sourcehaven-BV/rela/pkg/doccapture"
)

// TestCaptureSpecShotCopiesEveryField fails when a field added to
// doccapture.Shot is not copied by CaptureSpec.Shot, which would hide it
// from the browser.
func TestCaptureSpecShotCopiesEveryField(t *testing.T) {
	var spec CaptureSpec
	sv := reflect.ValueOf(&spec).Elem()
	shotType := reflect.TypeFor[doccapture.Shot]()
	for f := range shotType.Fields() {
		f := f
		dst := sv.FieldByName(f.Name)
		if !dst.IsValid() {
			t.Fatalf("CaptureSpec has no field %s", f.Name)
		}
		switch f.Type.Kind() {
		case reflect.String:
			dst.SetString("x")
		case reflect.Int:
			dst.SetInt(1)
		case reflect.Slice:
			dst.Set(reflect.MakeSlice(dst.Type(), 1, 1))
		default:
			t.Fatalf("field %s has kind %s; extend this test", f.Name, f.Type.Kind())
		}
	}
	got := reflect.ValueOf(spec.Shot())
	for i := range shotType.NumField() {
		if got.Field(i).IsZero() {
			t.Errorf("CaptureSpec.Shot does not copy %s", shotType.Field(i).Name)
		}
	}
}
