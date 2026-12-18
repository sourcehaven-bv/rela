package acl

import "context"

// DecideProposal decides whether the principal on ctx may propose req: what
// a.AuthorizeWrite answers when its client's write mode is left out. It is for
// a caller that plans a write and cannot perform one. Allow never permits a
// live write.
//
// It fails closed on an ACL it does not know. Nil: a accepted and denied.
func DecideProposal(ctx context.Context, a ACL, req WriteRequest) Decision {
	switch v := a.(type) {
	case *Declarative:
		r, deny := openWrite(ctx, v)
		if deny != nil {
			return *deny
		}
		return r.authorizeWrite(ctx, req)
	case NopACL:
		return Decision{Allow: true}
	case ReadOnlyACL:
		return v.AuthorizeWrite(ctx, req)
	}
	return Decision{RuleKind: "proposal", RuleID: "-", Reason: "this access control cannot plan a write"}
}
