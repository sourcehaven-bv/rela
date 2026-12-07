package entity

import (
	"errors"
	"reflect"
	"testing"
)

func TestDecodeRowOpsJSON(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    map[string][]RowOp
		wantErr bool
	}{
		{
			name: "all ops",
			in: `{"lines":[{"op":"insert","before":"a","values":{"qty":2}},` +
				`{"op":"update","key":"a","values":{"qty":null}},{"op":"remove","key":"b"}]}`,
			want: map[string][]RowOp{"lines": {
				{Op: RowInsert, Before: "a", Values: map[string]any{"qty": float64(2)}},
				{Op: RowUpdate, Key: "a", Values: map[string]any{"qty": nil}},
				{Op: RowRemove, Key: "b"},
			}},
		},
		{name: "trailing data", in: `{"l":[{"op":"remove","key":"a"}]} {}`, wantErr: true},
		{name: "null", in: `null`, wantErr: true},
		{name: "not an object", in: `[1]`, wantErr: true},
		{name: "empty object", in: `{}`, wantErr: true},
		{name: "empty op list", in: `{"l":[]}`, wantErr: true},
		{name: "op not an object", in: `{"l":["x"]}`, wantErr: true},
		{name: "unknown field", in: `{"l":[{"op":"remove","kye":"a"}]}`, wantErr: true},
		{name: "missing op", in: `{"l":[{"key":"a"}]}`, wantErr: true},
		{name: "key not a string", in: `{"l":[{"op":"remove","key":1}]}`, wantErr: true},
		{name: "values not an object", in: `{"l":[{"op":"insert","values":"x"}]}`, wantErr: true},
		{name: "bad json", in: `{`, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := DecodeRowOpsJSON([]byte(tc.in))
			if tc.wantErr {
				if !errors.Is(err, ErrRowOpsShape) {
					t.Fatalf("err = %v, want ErrRowOpsShape", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v, want %#v", got, tc.want)
			}
		})
	}
}
