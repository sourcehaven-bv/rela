package proposals

import (
	"cmp"
	"encoding/base64"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The years a cursor may name: inside what every backend can store.
const (
	minCursorYear = 1
	maxCursorYear = 9999
)

// Cursor is a position in the order [Store.List] returns: newest created
// first, then id descending.
type Cursor struct {
	Created time.Time
	ID      string
}

// Encode returns the opaque form a page hands back to its caller.
func (c Cursor) Encode() string {
	raw := strconv.FormatInt(Instant(c.Created).UnixMicro(), 10) + "|" + c.ID
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// DecodeCursor parses a cursor from [Cursor.Encode]. The empty string is the
// start, reported as ok false.
func DecodeCursor(s string) (Cursor, bool, error) {
	if s == "" {
		return Cursor{}, false, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return Cursor{}, false, invalid("malformed page cursor")
	}
	micros, id, found := strings.Cut(string(raw), "|")
	us, perr := strconv.ParseInt(micros, 10, 64)
	if !found || perr != nil || CheckID(id) != nil {
		return Cursor{}, false, invalid("malformed page cursor")
	}
	created := time.UnixMicro(us).UTC()
	if created.Year() < minCursorYear || created.Year() > maxCursorYear {
		return Cursor{}, false, invalid("malformed page cursor")
	}
	return Cursor{Created: created, ID: id}, true, nil
}

// After reports whether a changeset created at created with id id comes after
// c in list order.
func (c Cursor) After(created time.Time, id string) bool {
	return compareOrder(Instant(created), id, Instant(c.Created), c.ID) > 0
}

// compareOrder orders newest first, then id descending: a negative result
// puts a before b.
func compareOrder(aCreated time.Time, aID string, bCreated time.Time, bID string) int {
	if c := bCreated.Compare(aCreated); c != 0 {
		return c
	}
	return cmp.Compare(bID, aID)
}

// SortSummaries sorts summaries into list order.
func SortSummaries(ss []Summary) {
	slices.SortFunc(ss, func(a, b Summary) int { return compareOrder(a.Created, a.ID, b.Created, b.ID) })
}

// ClampLimit returns a page limit within 1..[MaxPage]; zero or less is
// [MaxPage].
func ClampLimit(n int) int {
	if n <= 0 || n > MaxPage {
		return MaxPage
	}
	return n
}

// Matches reports whether cs passes f.
func (f Filter) Matches(cs Changeset) bool {
	if f.Proposer != "" && cs.Proposer.Identity != f.Proposer {
		return false
	}
	if f.Source != "" && cs.Source != f.Source {
		return false
	}
	if len(f.Statuses) > 0 && !slices.Contains(f.Statuses, cs.Status) {
		return false
	}
	return f.Entity == "" || slices.ContainsFunc(IndexRefs(cs), func(r IndexedRef) bool {
		return r.Undecided && r.Ref.ID == f.Entity
	})
}
