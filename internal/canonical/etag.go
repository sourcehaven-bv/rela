package canonical

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"hash"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// BodyField names the body in hidden. It is the field name acl.yaml uses
// for it.
const BodyField = "_content"

// EntityETag is the validator of e as a caller sees it: e without the
// properties named in hidden or in e.Redacted, its raw body unless hidden
// names [BodyField], and edges, the edges served with it. A hidden value never reaches the hash, so the
// validator cannot be used to test guesses of it. It formats the body, so do
// not use it on a list path.
//
// The data-entry API serves it as the ETag, and the changeset review hands it
// out with nil edges as the version of a row.
func EntityETag(e *entity.Entity, hidden map[string]struct{}, edges []*entity.Relation) string {
	view := entityView(e, hidden)
	return ViewETag(SumEntity(view), view.Content, edges)
}

// ViewETag is the validator for a row whose view hash is view, served with
// the raw body rawBody and the edges edges.
//
// The raw body is folded because the view hash formats the body: a backend
// that stores the raw body would otherwise keep the validator across a
// formatting-only edit.
func ViewETag(view Digest, rawBody string, edges []*entity.Relation) string {
	h := sha256.New()
	_, _ = h.Write(view[:])
	etagField(h, rawBody)

	edgeKeys := make([][2]string, 0, len(edges))
	for _, edge := range edges {
		edgeKeys = append(edgeKeys, [2]string{edge.Type, edge.To})
	}
	slices.SortFunc(edgeKeys, func(a, b [2]string) int {
		if c := strings.Compare(a[0], b[0]); c != 0 {
			return c
		}
		return strings.Compare(a[1], b[1])
	})
	for _, k := range edgeKeys {
		etagField(h, k[0])
		etagField(h, k[1])
	}

	sum := h.Sum(nil)
	return fmt.Sprintf("\"%s\"", base64.StdEncoding.EncodeToString(sum[:8]))
}

// etagField writes s length-prefixed, so no value can forge another field
// boundary.
func etagField(h hash.Hash, s string) {
	var n [8]byte
	binary.BigEndian.PutUint64(n[:], uint64(len(s)))
	_, _ = h.Write(n[:])
	_, _ = h.Write([]byte(s))
}

// entityView returns e without the properties named in hidden or in
// e.Redacted, and without its body when either names [BodyField]. It never
// mutates e. e.Redacted is the redacting reader's own
// record of what it withheld; removing both keeps a hidden value out of the
// hash if the two ever diverge.
func entityView(e *entity.Entity, hidden map[string]struct{}) entity.Entity {
	view := *e
	if len(hidden) == 0 && len(e.Redacted) == 0 {
		return view
	}
	if _, h := hidden[BodyField]; h || e.IsRedacted(BodyField) {
		view.Content = ""
	}
	view.Properties = make(map[string]any, len(e.Properties))
	for k, v := range e.Properties {
		if _, h := hidden[k]; h || e.IsRedacted(k) {
			continue
		}
		view.Properties[k] = v
	}
	return view
}
