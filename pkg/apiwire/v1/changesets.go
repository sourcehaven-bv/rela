package v1

// ChangesetSummary is one changeset of the caller as
// `GET /_changesets/mine` lists it (TKT-45J3MAF). It has no ops and one
// total count: a count per state would show what happened to rows the caller
// cannot read.
type ChangesetSummary struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Created string `json:"created"`
	Expires string `json:"expires"`
	// Changes is the number of ops.
	Changes int `json:"changes"`
}

// ChangesetList is one page of the caller's changesets, newest first.
type ChangesetList struct {
	Changesets []ChangesetSummary `json:"changesets"`
	// NextCursor is the `after` of the next page, absent after the last.
	NextCursor string `json:"next_cursor,omitempty"`
}

// Changeset is one changeset of the caller with its ops, as
// `GET /_changesets/mine/{id}` serves it.
type Changeset struct {
	ChangesetSummary
	Ops []ChangesetOp `json:"ops"`
}

// ChangesetOp is one op as its proposer may see it later. It names what
// changes and holds no values: a stored value or a reviewer's edit could be
// one the caller may not read now.
type ChangesetOp struct {
	Seq  int    `json:"seq"`
	Kind string `json:"kind"`
	Type string `json:"type"`
	// Target is the address of the entity, or both ends and the type of a
	// relation. An entity the caller cannot read now is "(not available)",
	// and State is then absent.
	Target     string   `json:"target"`
	Properties []string `json:"properties"`
	// Body reports that the op changes the body.
	Body  bool   `json:"body,omitempty"`
	State string `json:"state,omitempty"`
}

// ChangesetReview exposes metadata for visible operations only. The count
// combines unavailable, erased and hidden operations without their states.
type ChangesetReview struct {
	ID     string        `json:"id"`
	Ops    []ChangesetOp `json:"ops"`
	Hidden int           `json:"hidden_ops"`
}
