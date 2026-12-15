package bodyhunk

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func keepAll(int) bool { return true }

func TestDiffRoundTrip(t *testing.T) {
	long := strings.Repeat("lorem ipsum dolor sit amet ", 40)
	tests := []struct {
		name, base, proposed string
		hunks                int
	}{
		{name: "equal", base: "a\nb\n", proposed: "a\nb\n", hunks: 0},
		{name: "both empty", base: "", proposed: "", hunks: 0},
		{name: "insert at start", base: "b\nc\n", proposed: "a\nb\nc\n", hunks: 1},
		{name: "insert in middle", base: "a\nc\n", proposed: "a\nb\nc\n", hunks: 1},
		{name: "insert at end", base: "a\nb\n", proposed: "a\nb\nc\n", hunks: 1},
		{name: "delete at start", base: "a\nb\nc\n", proposed: "b\nc\n", hunks: 1},
		{name: "delete in middle", base: "a\nb\nc\n", proposed: "a\nc\n", hunks: 1},
		{name: "delete at end", base: "a\nb\nc\n", proposed: "a\nb\n", hunks: 1},
		{name: "replace at start", base: "a\nb\nc\n", proposed: "x\nb\nc\n", hunks: 1},
		{name: "replace in middle", base: "a\nb\nc\n", proposed: "a\nx\nc\n", hunks: 1},
		{name: "replace at end", base: "a\nb\nc\n", proposed: "a\nb\nx\n", hunks: 1},
		{name: "delete everything", base: "a\nb\n", proposed: "", hunks: 1},
		{name: "no trailing newline", base: "a\nb", proposed: "a\nb\n", hunks: 1},
		{name: "two separate edits", base: "a\nb\nc\nd\ne\n", proposed: "x\nb\nc\nd\ny\n", hunks: 2},
		{name: "edit in a long line", base: "x\n" + long + "\ny\n", proposed: "x\n" + strings.Replace(long, "dolor", "DOLOR", 1) + "\ny\n", hunks: 1},
		{name: "adjacent words merge", base: "one two three\n", proposed: "one 2 3\n", hunks: 1},
		{name: "CRLF", base: "a\r\nb\r\nc\r\n", proposed: "a\r\nx\r\nc\r\n", hunks: 1},
		{name: "unicode words", base: "héllo wörld\n", proposed: "héllo wereld\n", hunks: 1},
		{name: "invalid utf8", base: "a\xff b\n", proposed: "a\xfe b\n", hunks: 1},
		{name: "no newline either side", base: "a b", proposed: "a c", hunks: 1},
		{name: "newline on one side only", base: "a b", proposed: "a\r\nb\r\n", hunks: 2},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			hunks, err := Diff(tc.base, tc.proposed)
			if err != nil {
				t.Fatalf("Diff: %v", err)
			}
			if len(hunks) != tc.hunks {
				t.Fatalf("got %d hunks, want %d: %+v", len(hunks), tc.hunks, hunks)
			}
			got, states := Apply(tc.base, hunks, keepAll)
			if got != tc.proposed {
				t.Fatalf("Apply = %q, want %q", got, tc.proposed)
			}
			for i, s := range states {
				if s != Applied {
					t.Errorf("hunk %d: %v", i, s)
				}
			}
		})
	}
}

func TestDiffSmallHunkInLongLine(t *testing.T) {
	long := strings.Repeat("word ", 500)
	hunks, err := Diff(long+"tail\n", long+"TAIL\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(hunks) != 1 || hunks[0].Old != "tail" || hunks[0].New != "TAIL" {
		t.Fatalf("hunks = %+v", hunks)
	}
}

func TestDiffContext(t *testing.T) {
	tests := []struct {
		name, base, proposed string
		want                 Hunk
	}{
		{
			name: "line in the middle", base: "a\nb\nc\nd\n", proposed: "a\nb\nX\nd\n",
			want: Hunk{Old: "c", New: "X", Prefix: "b\n", Suffix: "\nd\n"},
		},
		{
			name: "word mid line", base: "a\nb c d\ne\nf\n", proposed: "a\nb X d\ne\nf\n",
			want: Hunk{Old: "c", New: "X", Prefix: "a\nb ", Suffix: " d\ne\n"},
		},
		{
			name: "start of text", base: "a\nb\n", proposed: "X\nb\n",
			want: Hunk{Old: "a", New: "X", Prefix: "", Suffix: "\nb\n"},
		},
		{
			name: "insertion of a line", base: "a\nc\n", proposed: "a\nb\nc\n",
			want: Hunk{Old: "", New: "b\n", Prefix: "a\n", Suffix: "c\n"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			hunks, err := Diff(tc.base, tc.proposed)
			if err != nil {
				t.Fatal(err)
			}
			if len(hunks) != 1 || hunks[0] != tc.want {
				t.Fatalf("hunks = %+v, want %+v", hunks, tc.want)
			}
		})
	}
}

func TestDiffErrors(t *testing.T) {
	manyLines := strings.Repeat("x\n", MaxLines+1)
	tests := []struct {
		name, base, proposed string
		want                 error
	}{
		{name: "LF and CRLF", base: "a\nb\n", proposed: "a\r\nb\r\n", want: ErrLineEndings},
		{name: "mixed base", base: "a\r\nb\n", proposed: "a\r\nb\n", want: ErrLineEndings},
		{name: "mixed proposed", base: "a", proposed: "a\r\nb\n", want: ErrLineEndings},
		{name: "too many lines in base", base: manyLines, proposed: "x\n", want: ErrTooLarge},
		{name: "too many lines in proposed", base: "x\n", proposed: manyLines, want: ErrTooLarge},
		{name: "too many edits", base: lines("a", MaxEdits), proposed: lines("b", MaxEdits), want: ErrTooLarge},
		{name: "too many hunks", base: lines("a\nk", MaxHunks+1), proposed: lines("b\nk", MaxHunks+1), want: ErrTooLarge},
		{name: "word pass over budget", base: words("a", MaxEdits), proposed: words("b", MaxEdits), want: ErrTooLarge},
		{name: "ambiguous context", base: "x\nx\nx\nx\n", proposed: "x\nx\ny\nx\nx\n", want: ErrAmbiguous},
		{name: "empty base", base: "", proposed: "a\n", want: ErrAmbiguous},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Diff(tc.base, tc.proposed)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func lines(s string, n int) string {
	var b strings.Builder
	for i := range n {
		b.WriteString(s)
		b.WriteRune(rune('0' + i%10))
		b.WriteString("\n")
	}
	return b.String()
}

func words(s string, n int) string {
	return strings.Repeat(s+" ", n) + "\n"
}

func TestApply(t *testing.T) {
	tests := []struct {
		name   string
		live   string
		hunks  []Hunk
		keep   func(int) bool
		want   string
		states []State
	}{
		{
			name: "moved text relocates", live: "new\na\nb\nc\n",
			hunks: []Hunk{{Old: "b", New: "B", Prefix: "a\n", Suffix: "\nc\n"}},
			want:  "new\na\nB\nc\n", states: []State{Applied},
		},
		{
			name: "not found", live: "a\nz\nc\n",
			hunks: []Hunk{{Old: "b", New: "B", Prefix: "a\n", Suffix: "\nc\n"}},
			want:  "a\nz\nc\n", states: []State{Conflict},
		},
		{
			name: "found twice", live: "a\nb\na\nb\n",
			hunks: []Hunk{{Old: "b", New: "B", Prefix: "a\n"}},
			want:  "a\nb\na\nb\n", states: []State{Conflict},
		},
		{
			name: "overlapping occurrences count twice", live: "aaa",
			hunks: []Hunk{{Old: "a", New: "b", Prefix: "a"}},
			want:  "aaa", states: []State{Conflict},
		},
		{
			name: "empty pattern", live: "abc",
			hunks: []Hunk{{New: "x"}},
			want:  "abc", states: []State{Conflict},
		},
		{
			name: "overlap", live: "abcdef",
			hunks: []Hunk{{Old: "bcd", New: "X", Prefix: "a"}, {Old: "cde", New: "Y", Suffix: "f"}, {Old: "f", New: "F", Prefix: "x"}},
			want:  "abcdef", states: []State{Conflict, Conflict, Conflict},
		},
		{
			name: "touch", live: "abcdef",
			hunks: []Hunk{{Old: "bc", New: "X", Prefix: "a"}, {Old: "de", New: "Y", Suffix: "f"}},
			want:  "abcdef", states: []State{Conflict, Conflict},
		},
		{
			name: "two insertions at one point", live: "abcd",
			hunks: []Hunk{{New: "X", Prefix: "ab"}, {New: "Y", Suffix: "cd"}},
			want:  "abcd", states: []State{Conflict, Conflict},
		},
		{
			name: "insertion at the end of a span", live: "abcd",
			hunks: []Hunk{{Old: "b", New: "B", Prefix: "a"}, {New: "Y", Suffix: "cd"}},
			want:  "abcd", states: []State{Conflict, Conflict},
		},
		{
			name: "shared context does not touch", live: "abcde",
			hunks: []Hunk{{Old: "b", New: "B", Prefix: "a", Suffix: "cd"}, {Old: "d", New: "D", Prefix: "bc", Suffix: "e"}},
			want:  "aBcDe", states: []State{Applied, Applied},
		},
		{
			name: "conflict does not block others", live: "a\nb\nc\nd\n",
			hunks: []Hunk{{Old: "b", New: "B", Prefix: "a\n"}, {Old: "q", New: "Q"}, {Old: "d", New: "D", Prefix: "c\n"}},
			want:  "a\nB\nc\nD\n", states: []State{Applied, Conflict, Applied},
		},
		{
			name: "skipped hunk is not located", live: "a\nb\nc\n",
			hunks: []Hunk{{Old: "a", New: "A", Suffix: "\nb"}, {Old: "b", New: "B", Prefix: "\n"}},
			keep:  func(i int) bool { return i == 0 },
			want:  "A\nb\nc\n", states: []State{Applied, Skipped},
		},
		{
			name: "nil keep keeps all", live: "ab",
			hunks: []Hunk{{Old: "a", New: "A", Suffix: "b"}},
			want:  "Ab", states: []State{Applied},
		},
		{
			name: "no text inserted by another hunk is matched", live: "a-c",
			hunks: []Hunk{{Old: "a", New: "ab", Suffix: "-"}, {Old: "c", New: "C", Prefix: "b-"}},
			want:  "ab-c", states: []State{Applied, Conflict},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, states := Apply(tc.live, tc.hunks, tc.keep)
			if got != tc.want {
				t.Errorf("Apply = %q, want %q", got, tc.want)
			}
			if !slices.Equal(states, tc.states) {
				t.Errorf("states = %v, want %v", states, tc.states)
			}
		})
	}
}

func TestApplyOnEditedLive(t *testing.T) {
	base := "title\n\nfirst paragraph\n\nsecond paragraph\n"
	proposed := "title\n\nfirst paragraph, edited\n\nsecond paragraph\n"
	hunks, err := Diff(base, proposed)
	if err != nil {
		t.Fatal(err)
	}
	live := "intro\ntitle\n\nfirst paragraph\n\nsecond paragraph\nouttro\n"
	got, states := Apply(live, hunks, keepAll)
	want := "intro\ntitle\n\nfirst paragraph, edited\n\nsecond paragraph\nouttro\n"
	if got != want || !slices.Equal(states, []State{Applied}) {
		t.Fatalf("Apply = %q %v", got, states)
	}
}

func TestStateString(t *testing.T) {
	for s, want := range map[State]string{Applied: "applied", Conflict: "conflict", Skipped: "skipped", 0: "unknown"} {
		if s.String() != want {
			t.Errorf("%d: %q", int(s), s.String())
		}
	}
}

func BenchmarkDiffWorstCase(b *testing.B) {
	cases := []struct {
		name  string
		lines int
	}{
		{name: "256KiB", lines: 256 * 1024 / 2},
		{name: "MaxLines", lines: MaxLines},
	}
	for _, tc := range cases {
		base := alternating("a", "b", tc.lines)
		proposed := alternating("c", "d", tc.lines)
		b.Run(tc.name, func(b *testing.B) {
			b.SetBytes(int64(len(base)))
			for b.Loop() {
				if _, err := Diff(base, proposed); !errors.Is(err, ErrTooLarge) {
					b.Fatalf("err = %v", err)
				}
			}
		})
	}
	repeated := strings.Repeat("x ", 128*1024) + "\n"
	changed := strings.Repeat("x y ", 64*1024) + "\n"
	b.Run("repetitive tokens", func(b *testing.B) {
		b.SetBytes(int64(len(repeated)))
		for b.Loop() {
			if _, err := Diff(repeated, changed); !errors.Is(err, ErrTooLarge) {
				b.Fatalf("err = %v", err)
			}
		}
	})
}

// TestBudget pins that diffs paid from one budget stop at its total, and that
// a failed diff spends its share.
func TestBudget(t *testing.T) {
	b := NewBudget(6)
	if _, err := b.Diff("a\nb\n", "a\nB\n"); err != nil {
		t.Fatalf("first diff: %v", err)
	}
	if _, err := b.Diff("a\nb\nc\nd\n", "A\nB\nC\nD\n"); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("second diff: err = %v, want ErrTooLarge", err)
	}
	if _, err := b.Diff("a\n", "b\n"); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("after the budget: err = %v, want ErrTooLarge", err)
	}
	if hunks, err := b.Diff("same\n", "same\n"); err != nil || hunks != nil {
		t.Fatalf("an unchanged body costs nothing: %v %v", hunks, err)
	}
	if _, err := NewBudget(MaxEdits * 4).Diff(alternating("a", "b", 4000), alternating("c", "d", 4000)); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("one diff stays under MaxEdits: err = %v", err)
	}
}

func alternating(x, y string, n int) string {
	var b strings.Builder
	for i := range n {
		if i%2 == 0 {
			b.WriteString(x)
		} else {
			b.WriteString(y)
		}
		b.WriteString("\n")
	}
	return b.String()
}
