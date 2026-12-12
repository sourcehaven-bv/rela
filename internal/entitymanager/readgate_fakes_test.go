package entitymanager_test

import (
	"github.com/Sourcehaven-BV/rela/internal/acl"
)

// hideIDVerdicts answers the entitymanager read gate for test ACLs that hide
// by id: every face of an id hidden does not name, no face of the others.
func hideIDVerdicts(idsByType map[string][]string, hidden func(id string) bool) map[string]acl.FaceVerdicts {
	out := make(map[string]acl.FaceVerdicts, len(idsByType))
	for typ, ids := range idsByType {
		byID := map[string]acl.FaceVerdict{}
		for _, id := range ids {
			if !hidden(id) {
				byID[id] = acl.AllFacesVerdict()
			}
		}
		out[typ] = acl.PerEntityVerdicts(byID)
	}
	return out
}
