package bodyhunk

// group is one changed run in a token diff: a[aStart:aEnd] became
// b[bStart:bEnd]. Groups are separated by at least one equal token.
type group struct {
	aStart, aEnd, bStart, bEnd int
}

// diffTokens returns the changed runs between a and b and the edit distance.
// It reports false, without computing a full diff, once the edit distance
// passes maxD.
func diffTokens(a, b []string, maxD int) ([]group, int, bool) {
	pre := commonPrefix(a, b)
	suf := commonSuffix(a[pre:], b[pre:])
	del, ins, d, ok := myers(a[pre:len(a)-suf], b[pre:len(b)-suf], maxD)
	if !ok {
		return nil, d, false
	}
	return groupsOf(del, ins, pre), d, true
}

func commonPrefix(a, b []string) int {
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	return n
}

func commonSuffix(a, b []string) int {
	n := 0
	for n < len(a) && n < len(b) && a[len(a)-1-n] == b[len(b)-1-n] {
		n++
	}
	return n
}

// myers runs the greedy Myers diff and stops after maxD rounds, so its cost
// is bounded by the cap and not by the size of the inputs times their real
// distance. It returns which tokens of a are deleted and which of b are
// inserted.
func myers(a, b []string, maxD int) (del, ins []bool, dist int, ok bool) {
	n, m := len(a), len(b)
	if abs(n-m) > maxD {
		return nil, nil, abs(n - m), false
	}
	var trace [][]int32
	for d := range maxD + 1 {
		v := make([]int32, 2*d+1)
		for k := -d; k <= d; k += 2 {
			x := furthestStart(trace, d, k)
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			v[k+d] = int32(x) //nolint:gosec // x <= len(a), which fits in int32 for any body under the caps
			if x >= n && y >= m {
				del, ins = backtrack(append(trace, v), n, m)
				return del, ins, d, true
			}
		}
		trace = append(trace, v)
	}
	return nil, nil, maxD + 1, false
}

// furthestStart returns the x where diagonal k starts in round d: one step
// down from diagonal k+1 or one step right from diagonal k-1, whichever
// reached further in round d-1.
func furthestStart(trace [][]int32, d, k int) int {
	if d == 0 {
		return 0
	}
	if movesDown(trace[d-1], d, k) {
		return int(trace[d-1][k+1+d-1])
	}
	return int(trace[d-1][k-1+d-1]) + 1
}

func movesDown(prev []int32, d, k int) bool {
	return k == -d || (k != d && prev[k-1+d-1] < prev[k+1+d-1])
}

func backtrack(trace [][]int32, n, m int) (del, ins []bool) {
	del, ins = make([]bool, n), make([]bool, m)
	x, y := n, m
	for d := len(trace) - 1; d > 0; d-- {
		prev := trace[d-1]
		k := x - y
		down := movesDown(prev, d, k)
		pk := k - 1
		if down {
			pk = k + 1
		}
		px := int(prev[pk+d-1])
		py := px - pk
		if down {
			ins[py] = true
		} else {
			del[px] = true
		}
		x, y = px, py
	}
	return del, ins
}

func groupsOf(del, ins []bool, offset int) []group {
	var groups []group
	i, j := 0, 0
	for i < len(del) || j < len(ins) {
		if (i < len(del) && del[i]) || (j < len(ins) && ins[j]) {
			g := group{aStart: i + offset, bStart: j + offset}
			for (i < len(del) && del[i]) || (j < len(ins) && ins[j]) {
				for i < len(del) && del[i] {
					i++
				}
				for j < len(ins) && ins[j] {
					j++
				}
			}
			g.aEnd, g.bEnd = i+offset, j+offset
			groups = append(groups, g)
			continue
		}
		i++
		j++
	}
	return groups
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
