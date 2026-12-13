package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	mcpgo "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

// ProposalWriter opens, submits and lists the changesets of the caller, whose
// writes [Deps.EntityManager] then proposes. [proposer.Writer] implements it.
type ProposalWriter interface {
	OpenChangeset(ctx context.Context, source, id string) (*proposer.Session, error)
	Submit(ctx context.Context, source, id string) (proposer.Summary, error)
	Withdraw(ctx context.Context, source, id string) error
	List(ctx context.Context, source, after string) ([]proposer.Summary, string, error)
	Describe(ctx context.Context, source, id string) (proposer.Summary, []proposer.Change, error)
}

// changesetArg names the argument that says which proposal a call is about.
const changesetArg = "changeset"

// The source labels of a changeset. They differ because stdio has no policy.
const (
	sourceHTTP  = "mcp"
	sourceStdio = "mcp-stdio"
)

// proposingTools are the tools whose write a client in proposal mode may
// propose, when [Deps.Proposals] is set. They go through [proposeCall].
var proposingTools = map[string]bool{
	"create_entity": true, "update_entity": true, "delete_entity": true,
	"create_relation": true, "delete_relation": true,
}

// changesetTools change only the caller's own changesets, so they are allowed
// in proposal mode.
var changesetTools = map[string]bool{"submit_changeset": true, "withdraw_changeset": true}

// keptSession is the changeset that a stdio server adds to when a call names
// none. It lives on the [Server], so a reload keeps it.
type keptSession struct {
	mu      sync.Mutex
	session *proposer.Session
	// used reports that the changeset has been stored.
	used bool
}

// WithKeptChangeset makes the server keep one changeset for its whole life: a
// change by a client in proposal mode goes there when the call names none.
// Only the stdio wiring passes it, whose process serves one client. A server
// over HTTP serves many, so there such a call starts a new changeset.
func WithKeptChangeset() Option {
	return func(s *Server) { s.kept = &keptSession{} }
}

func changesetSource(s *Server) string {
	if s.kept != nil {
		return sourceStdio
	}
	return sourceHTTP
}

// open returns the kept session. It starts a new one when there is none, or
// when the kept one is submitted, withdrawn or expired.
func (k *keptSession) open(ctx context.Context, w ProposalWriter, source string) (*proposer.Session, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.session != nil && k.used {
		_, err := w.OpenChangeset(ctx, source, k.session.Changeset())
		switch {
		case err == nil:
		case errors.Is(err, proposals.ErrNotFound), errors.Is(err, proposals.ErrConflict):
			k.session = nil
		default:
			return nil, err
		}
	}
	if k.session == nil {
		fresh, err := w.OpenChangeset(ctx, source, "")
		if err != nil {
			return nil, err
		}
		k.session, k.used = fresh, false
	}
	return k.session, nil
}

// markUsed notes that session has a stored change.
func (k *keptSession) markUsed(session *proposer.Session) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.used = k.used || k.session == session
}

// openSession returns the session of a call that names the changeset id, or
// none.
func openSession(ctx context.Context, s *Server, w ProposalWriter, id string) (*proposer.Session, error) {
	if id == "" && s.kept != nil {
		return s.kept.open(ctx, w, changesetSource(s))
	}
	return w.OpenChangeset(ctx, changesetSource(s), id)
}

// proposing wraps the handler of one of [proposingTools]. A live call goes
// straight to it, and may not name a changeset: the client then believes that
// a person reviews what it writes.
func proposing(s *Server, handler mcpgo.ToolHandler) mcpgo.ToolHandler {
	return func(ctx context.Context, req *mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		id, err := changesetOf(newToolRequest(req))
		if err != nil {
			return errorResult(err.Error()), nil
		}
		if writemode.From(ctx) != writemode.Live {
			return proposeCall(ctx, s, id, req, handler)
		}
		if id != "" {
			return errorResult("this client writes live, so it has no proposals; nothing was written. " +
				"Leave out `changeset` to write"), nil
		}
		return handler(ctx, req)
	}
}

// changesetOf returns the changeset that a call names; empty for none.
func changesetOf(args toolRequest) (string, error) {
	raw, given := args.GetArguments()[changesetArg]
	if !given || raw == nil {
		return "", nil
	}
	id, ok := raw.(string)
	if !ok {
		return "", errors.New("argument `changeset` is not a string")
	}
	return strings.TrimSpace(id), nil
}

// proposeCall runs handler with its writes going to a changeset, and answers
// by what was recorded. With a receipt the change is in the changeset, so the
// answer reports it, also when the handler failed afterwards. Without one
// nothing was proposed, so the answer is an error, whatever the handler says.
func proposeCall(
	ctx context.Context, s *Server, id string, req *mcpgo.CallToolRequest, handler mcpgo.ToolHandler,
) (*mcpgo.CallToolResult, error) {
	snap := snapshotFor(ctx, s)
	session, err := openSession(ctx, s, snap.deps.Proposals, id)
	if err != nil {
		return errorResult(err.Error()), nil
	}
	rows, err := visibility.WithCreatedRows(snap.deps.Store, session.Created)
	if err != nil { // coverage-ignore: both arguments are set
		return errorResult(err.Error()), nil
	}
	deps := snap.deps
	deps.Store = proposalReader{GraphReader: deps.Store, rows: rows}
	callCtx, call := proposer.WithSession(withSnapshot(ctx, newSnapshot(deps)), session)

	res, handlerErr := handler(callCtx, req)
	receipts := call.Receipts()
	if len(receipts) == 0 {
		if handlerErr != nil || (res != nil && res.IsError) {
			return res, handlerErr
		}
		return errorResult("nothing was proposed and nothing was written"), nil
	}
	if s.kept != nil {
		s.kept.markUsed(session)
	}
	if handlerErr != nil {
		s.logger.WarnContext(ctx, "mcp: a tool failed after its change was proposed",
			"changeset", session.Changeset(), "err", handlerErr)
	}
	return textResult(receiptText(snap, s.kept != nil, receipts)), nil
}

// receiptText tells the client what was proposed and how to go on. It holds
// only what the client gave, and the ids that rela chose.
func receiptText(snap *snapshot, kept bool, receipts []proposer.Receipt) string {
	var b strings.Builder
	for _, r := range receipts {
		b.WriteString(prefixWarnings(r.Warnings))
		if r.Kind == string(entitymanager.ChangeCreate) || r.Kind == string(entitymanager.ChangePatch) {
			b.WriteString(typeNotice(snap.deps.Meta, r.Type))
		}
	}
	for _, r := range receipts {
		fmt.Fprintf(&b, "PROPOSED, not written: change %d of proposal %s: %s %s %s\n",
			r.Op, r.Changeset, r.Kind, r.Type, r.Target)
	}
	id := receipts[0].Changeset
	if kept {
		b.WriteString("Your next change goes into the same proposal. ")
	} else {
		fmt.Fprintf(&b, "Pass changeset=%s with your next change to add it to this proposal. ", id)
	}
	fmt.Fprintf(&b, "When the proposal is complete, call submit_changeset with changeset=%s; "+
		"a person then reviews it.", id)
	return b.String()
}

// proposalReader adds the rows that the changeset creates to what the write
// tools look up. The entities of the graph it answers as the wrapped reader.
type proposalReader struct {
	GraphReader

	rows visibility.CreatedRows
}

func (p proposalReader) WriteTarget(ctx context.Context, addr string) (entity.Ref, error) {
	return p.rows.WriteTarget(ctx, addr)
}

func (p proposalReader) Family(ctx context.Context, id string) (visibility.Family, bool, error) {
	return p.rows.Family(ctx, id)
}

// Resolve returns the stored row, or the new row at addr.
func (p proposalReader) Resolve(ctx context.Context, addr string) (*entity.Entity, error) {
	e, err := p.GraphReader.Resolve(ctx, addr)
	if errors.Is(err, store.ErrNotFound) {
		if row := p.rows.Row(addr); row != nil {
			return row, nil
		}
	}
	return e, err
}
