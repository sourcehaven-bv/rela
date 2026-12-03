package pages

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/baseline"
	"github.com/vloothuis-lieuwes/halyard/go/server"

	"github.com/Sourcehaven-BV/rela/internal/halyardui/source"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// ReadError maps the error of a read for a page to the page's error: a
// 400, 404 or 410 from rela is [server.ErrNotFound], so a hidden entity is
// indistinguishable from a missing one; a 403, which rela answers only for
// a config capability, is [server.ErrForbidden]. Anything else is an
// internal error.
func ReadError(err error) error {
	p := source.AsAPIError(err)
	if p == nil {
		return err
	}
	switch p.Status {
	case http.StatusBadRequest, http.StatusNotFound, http.StatusGone:
		return fmt.Errorf("%w: rela answered %d", server.ErrNotFound, p.Status)
	case http.StatusForbidden:
		return fmt.Errorf("%w: rela answered %d", server.ErrForbidden, p.Status)
	}
	return err
}

// Refused is a refused outcome with problems.
func Refused(problems ...halyard.Problem) *halyard.Outcome {
	return &halyard.Outcome{Outcome: halyard.Refused, Refused: problems}
}

// Stored is a stored outcome with rela's warnings on subject.
func Stored(subject string, warnings []v1.Warning) *halyard.Outcome {
	out := &halyard.Outcome{Outcome: halyard.Stored}
	for _, w := range warnings {
		out.Warnings = append(out.Warnings, halyard.Problem{
			Code: w.Code, Path: FieldPointer(w.Path), Subject: subject, Detail: w.Detail,
		})
	}
	return out
}

// WriteOutcome maps the error of a write on subject to a refused outcome:
// 412 is stale with the conflicting fields, 403 forbidden, 404 not_found,
// 400 and 422 invalid with rela's field errors, 409 conflict. A refusal of
// the loopback itself (401, 405) or a transport failure stays an error,
// because it is a fault of the server, not of the user's write.
func WriteOutcome(subject string, err error) (*halyard.Outcome, error) {
	p := source.AsAPIError(err)
	if p == nil {
		return nil, err
	}
	switch p.Status {
	case http.StatusPreconditionFailed:
		return Refused(staleProblems(subject, p)...), nil
	case http.StatusForbidden:
		return Refused(halyard.Problem{Code: halyard.CodeForbidden, Subject: subject,
			Detail: titleOr(p, "You may not do this.")}), nil
	case http.StatusNotFound, http.StatusGone:
		return Refused(halyard.Problem{Code: halyard.CodeNotFound, Subject: subject, Detail: "No such item."}), nil
	case http.StatusConflict:
		return Refused(halyard.Problem{Code: halyard.CodeConflict, Subject: subject,
			Detail: titleOr(p, "This conflicts with the stored data.")}), nil
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return Refused(invalidProblems(subject, p)...), nil
	}
	return nil, errors.Join(errors.New("pages: write failed"), err)
}

func staleProblems(subject string, p *source.APIError) []halyard.Problem {
	var out []halyard.Problem
	if p.Conflicts != nil {
		for _, name := range slices.Sorted(maps.Keys(p.Conflicts.Properties)) {
			out = append(out, halyard.Problem{
				Code: halyard.CodeStale, Path: "/fields/" + name, Subject: subject, Detail: "Changed by someone else.",
			})
		}
	}
	if len(out) == 0 {
		out = append(out, halyard.Problem{Code: halyard.CodeStale, Subject: subject, Detail: "Changed by someone else."})
	}
	return out
}

func invalidProblems(subject string, p *source.APIError) []halyard.Problem {
	var out []halyard.Problem
	for _, e := range p.Errors {
		detail := e.Message
		if detail == "" {
			detail = e.Detail
		}
		out = append(out, halyard.Problem{
			Code: halyard.CodeInvalid, Path: FieldPointer(e.Source.Pointer), Subject: subject, Detail: detail,
		})
	}
	if len(out) == 0 {
		out = append(out, halyard.Problem{Code: halyard.CodeInvalid, Subject: subject,
			Detail: titleOr(p, "The value is not valid.")})
	}
	return out
}

func titleOr(p *source.APIError, fallback string) string {
	if p.Title != "" {
		return p.Title
	}
	return fallback
}

// FieldPointer maps a JSON pointer into a rela entity to one into a Halyard
// block's fields: /properties/<name>... becomes /fields/<name>.... Other
// pointers are kept.
func FieldPointer(ptr string) string {
	if rest, ok := strings.CutPrefix(ptr, "/properties/"); ok {
		return "/fields/" + rest
	}
	return ptr
}

// stubPage is a page of the baseline vocabulary only: a section titled
// title over one entry that says the lens is not in this UI yet.
func stubPage(title, lens string) *halyard.Page {
	entry := baseline.EntryV1{
		Fields: []baseline.Field{{Label: "Lens", Value: lens}},
		Text:   "This view is not available in the Halyard UI yet.",
	}
	return &halyard.Page{
		Title: title,
		Blocks: []halyard.Block{{
			ID: "stub", Type: baseline.TypeEntryV1, Label: title, Props: entry.Encode(),
		}},
		Markup: []halyard.Markup{{
			ID: "main", Kind: baseline.TypeSectionV1, Label: title, Start: "stub", End: "stub",
		}},
	}
}
