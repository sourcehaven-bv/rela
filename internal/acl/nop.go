package acl

import "context"

// NopACL is the explicit opt-out: allows every write. Wired by
// appbuild when no acl.yaml is present (PR 3) so projects that don't
// care about access control run unchanged.
//
// "Explicit opt-out" matters: [entitymanager.Deps] rejects a nil ACL
// at construction, so callers must wire NopACL by name when they
// actually want allow-all. Defaulting nil to NopACL would silently
// disable the gate if the wiring forgot a step.
type NopACL struct{}

// AuthorizeWrite returns Allow=true, except in proposal mode: that mode is set
// by the caller's configuration, not by a policy, so it holds without one.
func (NopACL) AuthorizeWrite(ctx context.Context, _ WriteRequest) Decision {
	if deny := writeModeDenial(ctx, nil); deny != nil {
		return *deny
	}
	return Decision{Allow: true}
}
