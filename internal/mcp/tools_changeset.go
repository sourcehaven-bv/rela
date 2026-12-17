package mcp

import (
	"context"
	"fmt"
	"time"

	mcpgo "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Sourcehaven-BV/rela/internal/proposer"
)

// proposalInstruction is the part of the server instructions about proposals.
const proposalInstruction = " A client in proposal mode writes nothing itself: create_entity, update_entity, " +
	"delete_entity, create_relation and delete_relation then answer `PROPOSED`, and a person decides. " +
	"Put changes that belong together in one proposal with the `changeset` argument, and call submit_changeset " +
	"when it is complete. The read tools keep showing the graph without your proposals."

// registerChangesetTools registers the tools over the caller's own proposals.
// Without [Deps.Proposals] there are none.
func registerChangesetTools(s *Server) {
	if s.deps().Proposals == nil {
		return
	}
	addTool(s, toolShowChangeset(), changesetTool(s, showChangeset))
	addTool(s, toolSubmitChangeset(), changesetTool(s, submitChangeset))
	addTool(s, toolWithdrawChangeset(), changesetTool(s, withdrawChangeset))
}

// changesetOption declares the `changeset` argument of a tool that can
// propose, when this server has proposals.
func changesetOption(s *Server) []toolOption {
	if s.deps().Proposals == nil {
		return nil
	}
	without := "Leave it out to start a new proposal"
	if s.kept != nil {
		without = "Leave it out to add to your current proposal"
	}
	return []toolOption{withString(changesetArg, description("Only in proposal mode: the id of your open proposal "+
		"to add this change to, as an earlier answer gave it. "+without))}
}

func toolShowChangeset() *mcpgo.Tool {
	return newTool("show_changeset",
		withDescription("List your own proposals, newest first, or the changes in one of them with their state. "+
			"It shows which properties a change sets, not the values. An entity that you cannot read, or that no longer "+
			"exists, shows as (not available). The change then has no state, and a submitted proposal no expiry. "+
			"The list shows no expiry for submitted proposals, and shows one as submitted when nothing is left to review."),
		withString(changesetArg, description("Proposal id. Leave it out to list your proposals")),
		withString("after", description("Only for the list: the `next` of the previous page")),
	)
}

func toolSubmitChangeset() *mcpgo.Tool {
	return newTool("submit_changeset",
		withDescription("Hand your open proposal to the reviewers. It takes no more changes after that."),
		withString(changesetArg, required(), description("Proposal id")),
	)
}

func toolWithdrawChangeset() *mcpgo.Tool {
	return newTool("withdraw_changeset",
		withDescription("Take back your proposal, as long as nobody has decided on it."),
		withString(changesetArg, required(), description("Proposal id")),
	)
}

// changesetCall is a call of a changeset tool.
type changesetCall struct {
	w      ProposalWriter
	rows   proposer.RowReader
	kept   *keptSession
	source string
	id     string
	args   toolRequest
}

// changesetTool binds a handler to the proposals of the current deps. A
// reload can take them away after the tools were registered.
func changesetTool(
	s *Server, handle func(ctx context.Context, c changesetCall) (*mcpgo.CallToolResult, error),
) mcpgo.ToolHandler {
	return func(ctx context.Context, req *mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		deps := snapshotFor(ctx, s).deps
		if deps.Proposals == nil {
			return errorResult("this server no longer takes proposals"), nil
		}
		c := changesetCall{
			w: deps.Proposals, rows: deps.Store, kept: s.kept, source: changesetSource(s), args: newToolRequest(req),
		}
		var err error
		if c.id, err = changesetOf(c.args); err != nil {
			return errorResult(err.Error()), nil
		}
		res, err := handle(ctx, c)
		if err != nil {
			return errorResult(err.Error()), nil
		}
		return res, nil
	}
}

func submitChangeset(ctx context.Context, c changesetCall) (*mcpgo.CallToolResult, error) {
	if _, err := c.args.RequireString(changesetArg); err != nil {
		return nil, err
	}
	sum, err := c.w.Submit(ctx, c.source, c.id)
	if err != nil {
		return nil, err
	}
	c.kept.drop(c.id)
	return textResult(fmt.Sprintf("Submitted proposal %s with %d change(s). A person reviews it; "+
		"show_changeset shows the state. A next change goes into a new proposal.", sum.ID, sum.Changes)), nil
}

func withdrawChangeset(ctx context.Context, c changesetCall) (*mcpgo.CallToolResult, error) {
	if _, err := c.args.RequireString(changesetArg); err != nil {
		return nil, err
	}
	if err := c.w.Withdraw(ctx, c.source, c.id); err != nil {
		return nil, err
	}
	c.kept.drop(c.id)
	return textResult("Withdrew proposal " + c.id), nil
}

// changesetView is a changeset on the wire.
type changesetView struct {
	Changeset string       `json:"changeset"`
	Status    string       `json:"status"`
	Created   time.Time    `json:"created"`
	Expires   time.Time    `json:"expires,omitzero"`
	Count     int          `json:"change_count"`
	Changes   []changeView `json:"changes,omitempty"`
}

// changeView is one change on the wire. It holds no values: those can be
// stored ones, or a reviewer's edit.
type changeView struct {
	Change     int      `json:"change"`
	Kind       string   `json:"kind"`
	Type       string   `json:"type"`
	Target     string   `json:"target"`
	Properties []string `json:"properties,omitempty"`
	Body       bool     `json:"body,omitempty"`
	State      string   `json:"state,omitempty"`
}

type changesetPage struct {
	Changesets []changesetView `json:"changesets"`
	Next       string          `json:"next,omitempty"`
}

func showChangeset(ctx context.Context, c changesetCall) (*mcpgo.CallToolResult, error) {
	if c.id == "" {
		found, next, err := c.w.List(ctx, c.source, c.args.GetString("after", ""))
		if err != nil {
			return nil, err
		}
		page := changesetPage{Changesets: make([]changesetView, len(found)), Next: next}
		for i, sum := range found {
			page.Changesets[i] = viewOf(sum)
		}
		return jsonResult(page), nil
	}
	sum, changes, err := c.w.Describe(ctx, c.rows, c.source, c.id)
	if err != nil {
		return nil, err
	}
	view := viewOf(sum)
	for _, ch := range changes {
		view.Changes = append(view.Changes, changeView{
			Change: ch.Op, Kind: ch.Kind, Type: ch.Type, Target: ch.Target, Properties: ch.Properties, Body: ch.Body,
			State: string(ch.State),
		})
	}
	return jsonResult(view), nil
}

func viewOf(sum proposer.Summary) changesetView {
	return changesetView{
		Changeset: sum.ID, Status: string(sum.Status), Created: sum.Created, Expires: sum.Expires, Count: sum.Changes,
	}
}
