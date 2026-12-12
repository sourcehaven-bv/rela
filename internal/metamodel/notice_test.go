package metamodel

import (
	"strconv"
	"strings"
	"testing"
)

func noticeSchema(notice string) string {
	return `entities:
  task:
    label: Task
    id_prefix: TSK
    notice: ` + strconv.Quote(notice) + `
    properties:
      title: { type: string }
`
}

func TestParse_EntityNotice(t *testing.T) {
	tests := []struct {
		name    string
		notice  string
		wantErr string
	}{
		{name: "unset", notice: ""},
		{name: "one sentence", notice: "This type is deprecated; use Project instead."},
		{name: "at the limit", notice: strings.Repeat("é", MaxNoticeLen)},
		{name: "too long", notice: strings.Repeat("a", MaxNoticeLen+1), wantErr: "notice is longer than 500 characters"},
		{name: "line break", notice: "first\nsecond", wantErr: "U+000A"},
		{name: "bidi override", notice: "use \u202Eevil", wantErr: "U+202E"},
		{name: "zero-width space", notice: "dep\u200Brecated", wantErr: "U+200B"},
		{name: "blank", notice: "   ", wantErr: "leading or trailing spaces"},
		{name: "padded", notice: " Deprecated.", wantErr: "leading or trailing spaces"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m, err := Parse([]byte(noticeSchema(tc.notice)))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("Parse error = %v, want one containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if got := m.Entities["task"].Notice; got != tc.notice {
				t.Errorf("Notice = %q, want %q", got, tc.notice)
			}
		})
	}
}

func TestParse_VariantInheritsNotice(t *testing.T) {
	schema := `entities:
  item:
    label: Item
    abstract: true
    notice: "Items are deprecated."
    properties:
      title: { type: string }
  book:
    label: Book
    id_prefix: BK
    extends: item
  film:
    label: Film
    id_prefix: FLM
    extends: item
    notice: "Films move to the media register."
`
	m, err := Parse([]byte(schema))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if got := m.Entities["book"].Notice; got != "Items are deprecated." {
		t.Errorf("book notice = %q, want the abstract type's", got)
	}
	if got := m.Entities["film"].Notice; got != "Films move to the media register." {
		t.Errorf("film notice = %q, want its own", got)
	}
}

// An abstract type's notice is served with the abstract type even when every
// variant replaces it, so it is checked on the abstract type too.
func TestParse_AbstractNoticeChecked(t *testing.T) {
	schema := `entities:
  item:
    label: Item
    abstract: true
    notice: "use \u202Eevil"
    properties:
      title: { type: string }
  book:
    label: Book
    id_prefix: BK
    extends: item
    notice: "Books are fine."
`
	_, err := Parse([]byte(schema))
	if err == nil || !strings.Contains(err.Error(), `entity "item"`) || !strings.Contains(err.Error(), "U+202E") {
		t.Fatalf("Parse error = %v, want the abstract type's notice refused", err)
	}
}
