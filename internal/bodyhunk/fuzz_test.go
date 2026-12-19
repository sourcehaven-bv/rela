package bodyhunk

import (
	"cmp"
	"slices"
	"strings"
	"testing"
)

func addSeeds(f *testing.F) {
	f.Helper()
	seeds := [][2]string{
		{"a\nb\nc\n", "a\nx\nc\n"},
		{"", ""},
		{"one two three\n", "one 2 three\nfour\n"},
		{"x\nx\nx\n", "x\ny\nx\n"},
		{"a\r\nb\r\n", "a\r\nc\r\n"},
		{"héllo wörld", "hello world"},
		{"title\n\npara one\n\npara two\n", "title\n\npara 1\n\npara two\nend\n"},
	}
	for _, s := range seeds {
		f.Add(s[0], s[1], "inserted\n", uint(3), uint64(0xff))
	}
}

func FuzzApplyRoundTrip(f *testing.F) {
	addSeeds(f)
	f.Fuzz(func(t *testing.T, base, proposed, _ string, _ uint, _ uint64) {
		hunks, err := Diff(base, proposed)
		if err != nil {
			return
		}
		got, states := Apply(base, hunks, nil)
		if got != proposed {
			t.Fatalf("Apply(base, Diff(base, p)) = %q, want %q", got, proposed)
		}
		for i, s := range states {
			if s != Applied {
				t.Fatalf("hunk %d %+v: %v", i, hunks[i], s)
			}
		}
	})
}

func FuzzApplyKeepsOutside(f *testing.F) {
	addSeeds(f)
	f.Fuzz(func(t *testing.T, base, proposed, extra string, pos uint, mask uint64) {
		hunks, err := Diff(base, proposed)
		if err != nil {
			return
		}
		at := int(pos % uint(len(base)+1))
		live := base[:at] + extra + base[at:]
		got, states := Apply(live, hunks, func(i int) bool { return mask&(1<<(i%64)) != 0 })
		if want := expectedSplice(t, live, hunks, states); got != want {
			t.Fatalf("Apply = %q, want %q", got, want)
		}
	})
}

// expectedSplice checks every applied hunk against the rules and returns
// live with exactly the applied spans replaced, so any byte outside them
// that changed shows as a mismatch.
func expectedSplice(t *testing.T, live string, hunks []Hunk, states []State) string {
	t.Helper()
	var spans []span
	for i, s := range states {
		if s != Applied {
			continue
		}
		pattern := hunks[i].Prefix + hunks[i].Old + hunks[i].Suffix
		at := strings.Index(live, pattern)
		if pattern == "" || at < 0 || strings.Contains(live[at+1:], pattern) {
			t.Fatalf("hunk %d applied without a unique match", i)
		}
		start := at + len(hunks[i].Prefix)
		spans = append(spans, span{hunk: i, start: start, end: start + len(hunks[i].Old)})
	}
	slices.SortFunc(spans, func(a, b span) int { return cmp.Compare(a.start, b.start) })
	var b strings.Builder
	prev := 0
	for i, s := range spans {
		if i > 0 && s.start <= spans[i-1].end {
			t.Fatalf("applied hunks %d and %d touch", spans[i-1].hunk, s.hunk)
		}
		b.WriteString(live[prev:s.start])
		b.WriteString(hunks[s.hunk].New)
		prev = s.end
	}
	b.WriteString(live[prev:])
	return b.String()
}
