package httpapi

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/channels"
	"github.com/Sourcehaven-BV/rela/internal/channels/filechannels"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/filelock"
	"github.com/Sourcehaven-BV/rela/internal/realtime"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/store/storetest"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// Budget tests (collection-reads.md): a channel page and a channel list
// make the same entity-store reads, header batches included, and the same
// channel-store reads at 10 rows as at 50. Each message names another
// entity, half of them hidden from the reader, so a per-row ref lookup or a
// per-row fallback for a hidden ref would show.

// countingChannels counts the read calls of a channel store by method.
// Writes pass through uncounted, as in storetest.Counting.
type countingChannels struct {
	channels.Store
	mu    sync.Mutex
	calls map[string]int
	// maxRows, when set, is the row ceiling ListWaiting passes on.
	maxRows int
	// anchors are the anchors of the last ListWaiting query.
	anchors []channels.Anchor
}

func newCountingChannels(s channels.Store) *countingChannels {
	return &countingChannels{Store: s, calls: map[string]int{}}
}

func (c *countingChannels) hit(method string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls[method]++
}

// reset clears the counters.
func (c *countingChannels) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = map[string]int{}
}

// snapshot returns a copy of the counters.
func (c *countingChannels) snapshot() map[string]int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return maps.Clone(c.calls)
}

func (c *countingChannels) Head(ctx context.Context, key channels.Key) (channels.Channel, error) {
	c.hit("Head")
	return c.Store.Head(ctx, key)
}

func (c *countingChannels) ListAddressed(
	ctx context.Context, r channels.Reader, kind channels.AddressKind, limit int,
) ([]channels.Addressed, error) {
	c.hit("ListAddressed")
	return c.Store.ListAddressed(ctx, r, kind, limit)
}

func (c *countingChannels) GetMessages(
	ctx context.Context, refs []channels.MessageRef,
) (map[channels.MessageRef]channels.Message, error) {
	c.hit("GetMessages")
	return c.Store.GetMessages(ctx, refs)
}

func (c *countingChannels) Get(ctx context.Context, key channels.Key, seq int64) (channels.Message, error) {
	c.hit("Get")
	return c.Store.Get(ctx, key, seq)
}

func (c *countingChannels) Messages(ctx context.Context, key channels.Key, page channels.Page) ([]channels.Message, error) {
	c.hit("Messages")
	return c.Store.Messages(ctx, key, page)
}

func (c *countingChannels) List(
	ctx context.Context, anchor channels.Anchor, typ string, state channels.State,
) ([]channels.Channel, error) {
	c.hit("List")
	return c.Store.List(ctx, anchor, typ, state)
}

func (c *countingChannels) ListEntity(ctx context.Context, id string) ([]channels.Channel, error) {
	c.hit("ListEntity")
	return c.Store.ListEntity(ctx, id)
}

func (c *countingChannels) ListByLifecycle(
	ctx context.Context, typ string, state channels.State, before time.Time,
) ([]channels.Channel, error) {
	c.hit("ListByLifecycle")
	return c.Store.ListByLifecycle(ctx, typ, state, before)
}

func (c *countingChannels) StalePending(ctx context.Context, before time.Time) ([]channels.PendingAction, error) {
	c.hit("StalePending")
	return c.Store.StalePending(ctx, before)
}

func (c *countingChannels) Audit(ctx context.Context, id string) ([]channels.AuditRecord, error) {
	c.hit("Audit")
	return c.Store.Audit(ctx, id)
}

func (c *countingChannels) Keys(ctx context.Context) ([]channels.Key, error) {
	c.hit("Keys")
	return c.Store.Keys(ctx)
}

func (c *countingChannels) Reads(
	ctx context.Context, r channels.Reader, keys []channels.Key,
) (map[channels.Key]channels.ReadState, error) {
	c.hit("Reads")
	return c.Store.Reads(ctx, r, keys)
}

func (c *countingChannels) ListReads(ctx context.Context, r channels.Reader, limit int) ([]channels.ReadMarker, error) {
	c.hit("ListReads")
	return c.Store.ListReads(ctx, r, limit)
}

func (c *countingChannels) SetRead(
	ctx context.Context, k channels.Key, r channels.Reader, seq int64, at time.Time,
) (channels.ReadState, bool, error) {
	c.hit("SetRead")
	return c.Store.SetRead(ctx, k, r, seq, at)
}

func (c *countingChannels) TypeRecords(ctx context.Context) (map[string]channels.TypeRecord, error) {
	c.hit("TypeRecords")
	return c.Store.TypeRecords(ctx)
}

// channelBudget is an app whose channel service reads the entity store and
// the channel store through counters.
type channelBudget struct {
	app      *App
	d        *acl.Declarative
	ch       *channelService
	counting *storetest.Counting
	chans    *countingChannels
}

// channelCost is what one request cost: the entity-store reads by method
// (a header batch is one of them) and the channel-store reads by method.
//
// rows is the entity-store cost, rows included. equal leaves it out: a
// page of n messages resolves n refs, so its rows grow with n by design.
// The scale tests pin the rows instead, at a fixed page over a growing
// store.
type channelCost struct {
	entity, channel map[string]int
	rows            storetest.Cost
}

func (c channelCost) String() string {
	return fmt.Sprintf("entity store %v (%s), channel store %v", c.entity, c.rows, c.channel)
}

func (c channelCost) equal(o channelCost) bool {
	return maps.Equal(c.entity, o.entity) && maps.Equal(c.channel, o.channel)
}

// newChannelBudgetWith seeds TKT-1 and n more tickets and n features, and
// wires a channel service, with yaml as realtime.yaml, over a counting
// entity store and a counting channel store. alice reads and updates
// tickets, and cannot read features.
func newChannelBudgetWith(t *testing.T, n int, yaml string) *channelBudget {
	t.Helper()
	return newChannelBudgetACL(t, n, yaml, false)
}

// newChannelBudgetACL is newChannelBudgetWith. With countACL, the ACL reads
// its role relations through the counting store and the policy declares
// one, so every permission check the channel service makes shows as a
// GetRelation in the entity-store counts.
func newChannelBudgetACL(t *testing.T, n int, yaml string, countACL bool) *channelBudget {
	t.Helper()
	return newChannelBudgetPadded(t, n, 0, yaml, countACL)
}

// newChannelBudgetPadded is newChannelBudgetACL plus pad tickets and pad
// features that no message names, so a read that scans the store reads
// more rows the larger pad is.
func newChannelBudgetPadded(t *testing.T, n, pad int, yaml string, countACL bool) *channelBudget {
	t.Helper()
	app := newTestAppV1(t)
	seedEntity(app, ticket1("one"))
	for i := range n {
		seedEntity(app, &entity.Entity{
			ID: fmt.Sprintf("TKT-%d", 100+i), Type: "ticket", Properties: map[string]any{"title": fmt.Sprintf("t%d", i)},
		})
		seedEntity(app, feature(fmt.Sprintf("FEAT-%d", 100+i), fmt.Sprintf("f%d", i)))
	}
	for i := range pad {
		seedEntity(app, &entity.Entity{
			ID: fmt.Sprintf("TKT-%d", 900000+i), Type: "ticket", Properties: map[string]any{"title": "pad"},
		})
		seedEntity(app, feature(fmt.Sprintf("FEAT-%d", 900000+i), "pad"))
	}
	counting := storetest.NewCounting(app.store)
	policy := &acl.Policy{
		Roles:       map[string]acl.RoleDef{"editor": {Read: []string{"ticket"}, Update: []string{"ticket"}}},
		Assignments: map[string]string{"alice": "editor"},
	}
	aclStore := app.store
	if countACL {
		policy.RoleRelations = map[string]acl.RoleRelationDef{"officer-of": {Confers: "editor"}}
		aclStore = counting
	}
	d := mustNewACL(t, policy, aclStore)
	setTestACL(t, app, d)
	cs, err := filechannels.New(storage.NewMemFS(), "/channels", filelock.ProcessPrivate{})
	if err != nil {
		t.Fatal(err)
	}
	chans := newCountingChannels(cs)
	ch := newChannelServiceOver(t, app.Meta(), counting, d, yaml, chans)
	if err := SetChannels(app, ch.svc); err != nil {
		t.Fatal(err)
	}
	return &channelBudget{app: app, d: d, ch: ch, counting: counting, chans: chans}
}

// get serves path as alice and returns what it cost.
func (b *channelBudget) get(t *testing.T, path string) (cost channelCost, body []byte) {
	t.Helper()
	b.counting.Reset()
	b.chans.reset()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, path, http.NoBody)
	b.app.handleV1DynamicRoutes(rec, req.WithContext(gateCtxFor(aliceCtx(), t, b.d)))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s = %d %s", path, rec.Code, rec.Body)
	}
	return b.cost(), rec.Body.Bytes()
}

// cost is what the counters hold.
func (b *channelBudget) cost() channelCost {
	return channelCost{entity: b.counting.Calls(), channel: b.chans.snapshot(), rows: b.counting.Cost()}
}

// budgetRef is the entity message i names: a ticket alice reads for an even
// i, a feature she cannot read for an odd one.
func budgetRef(i int) string {
	if i%2 == 0 {
		return fmt.Sprintf("TKT-%d", 100+i)
	}
	return fmt.Sprintf("FEAT-%d", 100+i)
}

// messagesCost is what a page of n messages costs alice under yaml. Every
// message must offer want as its actions, next to the message operations.
func messagesCost(t *testing.T, n int, yaml string, want []string) channelCost {
	t.Helper()
	return messagesCostPadded(t, n, 0, yaml, want)
}

// messagesCostPadded is messagesCost over a store padded with pad tickets
// and pad features no message names.
func messagesCostPadded(t *testing.T, n, pad int, yaml string, want []string) channelCost {
	t.Helper()
	b := newChannelBudgetPadded(t, n, pad, yaml, false)
	ctx := gateCtxFor(aliceCtx(), t, b.d)
	addr := realtime.RawAddress{EntityType: "ticket", Anchor: "TKT-1", Type: "room"}
	// The first post goes through the service, which records the
	// channel type and its refs; the rest go straight to the store,
	// past the post rate limit and the check that a ref is readable.
	if _, err := b.ch.svc.Post(ctx, addr, realtime.PostInput{
		Type: "text", Props: map[string]any{"body": "x", "about": budgetRef(0)},
	}); err != nil {
		t.Fatal(err)
	}
	key := channels.Key{Anchor: channels.Anchor{ID: "TKT-1"}, Type: "room"}
	for i := 1; i < n; i++ {
		if _, err := b.ch.store.Append(context.Background(), key, channels.NewMessage{
			Type: "text", Author: channels.Author{User: "alice"}, At: time.Now(),
			Props: map[string]any{"body": "x", "about": budgetRef(i)},
		}); err != nil {
			t.Fatal(err)
		}
	}
	got, body := b.get(t, fmt.Sprintf("%s/messages?limit=%d", roomPath, n))
	page := decodeAs[v1.MessagePage](t, body)
	if len(page.Messages) != n {
		t.Fatalf("page holds %d messages, want %d", len(page.Messages), n)
	}
	for _, m := range page.Messages {
		i := int(m.Seq) - 1
		ref, _ := m.Props["about"].(map[string]any)
		if i%2 == 0 {
			if ref["id"] != budgetRef(i) || ref["title"] == nil {
				t.Fatalf("message %d: readable ref = %v, want %s with a title", m.Seq, ref, budgetRef(i))
			}
			continue
		}
		if len(ref) != 1 || ref["restricted"] != true {
			t.Fatalf("message %d: hidden ref = %v, want only {restricted: true}", m.Seq, ref)
		}
	}
	for _, m := range page.Messages {
		// alice wrote every message: she may delete and edit each, also
		// one whose ref she cannot read (the edit keeps it).
		rowWant := append(slices.Clone(want), realtime.OpDelete, realtime.OpEdit)
		slices.Sort(rowWant)
		if !slices.Equal(m.Actions, rowWant) {
			t.Fatalf("message %d: _actions = %v, want %v", m.Seq, m.Actions, rowWant)
		}
	}
	return got
}

func TestChannelsBudget_Messages10vs50(t *testing.T) {
	cost := func(n int) channelCost { return messagesCost(t, n, channelTestRealtime, []string{"ack"}) }
	c10, c50 := cost(10), cost(50)
	if c10.entity["ListEntityHeaders"] == 0 || c10.channel["Messages"] == 0 {
		t.Fatalf("a counter is not on the read path: %s", c10)
	}
	if !c10.equal(c50) {
		t.Errorf("a message page grows with rows:\n10: %s\n50: %s", c10, c50)
	}
}

// TestChannelsBudget_MessagesScaleFree pins the rows a page of 10
// messages reads: the same over a store of 20 padding entities as over
// one of 200 ([indexedPad]).
func TestChannelsBudget_MessagesScaleFree(t *testing.T) {
	assertScaleFreeIndexed(t, func(pad int) (storetest.Cost, string) {
		c := messagesCostPadded(t, 10, pad, channelTestRealtime, []string{"ack"})
		return c.rows, c.String()
	})
}

// TestChannelsBudget_NoticeOutputsScaleFree is
// TestChannelsBudget_MessagesScaleFree for a page of notices.
func TestChannelsBudget_NoticeOutputsScaleFree(t *testing.T) {
	assertScaleFreeIndexed(t, func(pad int) (storetest.Cost, string) {
		c := noticesCostPadded(t, 10, pad)
		return c.rows, c.String()
	})
}

// TestChannelsBudget_ActionsReadNothing pins that the `_actions`
// affordance costs no store read: a page whose messages declare actions
// costs what the same page costs without them.
func TestChannelsBudget_ActionsReadNothing(t *testing.T) {
	without := strings.Replace(channelTestRealtime, `        actions:
          ack: { roles: [member] }
          accept: { roles: [member], promote_to: { type: ticket, map: { title: body } } }
`, "", 1)
	if without == channelTestRealtime {
		t.Fatal("the fixture no longer declares the actions this test removes")
	}
	with, bare := messagesCost(t, 10, channelTestRealtime, []string{"ack"}), messagesCost(t, 10, without, nil)
	if !with.equal(bare) {
		t.Errorf("_actions reads the store:\nwith actions: %s\nwithout:      %s", with, bare)
	}
}

// sessionThreadsWith is channelTestRealtime with a session on threads
// whose current state, s0, has n transitions, each by its own message type
// m<i>, that share one permission role (officer) and one entity-property
// role (owner). States s1..sn each have a transition by text with roles of
// their own (officer-i, owner-i), the last to the final state done. s0
// also has a timer (TKT-INM3AZ) and a reminder (TKT-36Z6X3), so due times
// and a reminder count are on the read path. Every
// post role list starts with member, which alice holds, so a post check
// asks no other role.
func sessionThreadsWith(n int) string {
	var roles, types, fan, rest strings.Builder
	textPost := []string{"member"}
	for i := range n {
		fmt.Fprintf(&types, "      m%d:\n        properties: { body: { type: string } }\n"+
			"        post: [member, officer, owner]\n", i)
		fmt.Fprintf(&fan, "            m%d: { to: s1, roles: [officer, owner] }\n", i)
	}
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&roles, "      officer-%d: { permission: chat.p%d }\n      owner-%d: { from: entity.status }\n", i, i, i)
		textPost = append(textPost, fmt.Sprintf("officer-%d", i), fmt.Sprintf("owner-%d", i))
		next := fmt.Sprintf("s%d", i+1)
		if i == n {
			next = "done"
		}
		fmt.Fprintf(&rest, "        s%d: { on: { text: { to: %s, roles: [officer-%d, owner-%d] } } }\n", i, next, i, i)
	}
	return strings.Replace(channelTestRealtime, `    roles:
      member: { from: attached }
    lifecycle:
      delete: { roles: [member] }
    message_types:
      text:
        properties: { body: { type: string } }
        post: [member]
  topics:`, `    roles:
      member:  { from: attached }
      officer: { permission: chat.p0 }
      owner:   { from: entity.status }
`+roles.String()+`    lifecycle:
      delete: { roles: [member] }
    message_types:
      text:
        properties: { body: { type: string } }
        post: [`+strings.Join(textPost, ", ")+`]
      nudge: { properties: { body: { type: string } }, post: [member] }
`+types.String()+`    session:
      initial: s0
      states:
        s0:
          on:
`+fan.String()+`          after: { stale: { period: 1h, to: done } }
`+rest.String()+`        done: { final: true }
      reminders:
        nudge: { in: [s0], every: 30m, first: 10m, post: { type: nudge, props: { body: "Any news?" } } }
  topics:`, 1)
}

// sessionThreads is channelTestRealtime with a small session on threads.
var sessionThreads = sessionThreadsWith(1)

// TestChannelsBudget_HeadSession pins that a head's cost does not grow
// with the transitions out of the current state or with the session: the
// same entity-store and channel-store calls for one transition out of s0
// and a session of 3 states as for 10 transitions out of s0 and 12 states.
// Every permission check reads a role relation through the counted store,
// so asking a role per transition, or a role of another state, shows.
// That the entity-property role is asked once is pinned in
// internal/realtime (TestAffordances_RolesAskedOnce).
func TestChannelsBudget_HeadSession(t *testing.T) {
	headCost := func(n int) channelCost {
		b := newChannelBudgetACL(t, 0, sessionThreadsWith(n), true)
		ch, err := b.ch.store.CreateMany(context.Background(), channels.Anchor{ID: "TKT-1"}, channels.NewChannel{
			Type: "threads", Title: "thread", By: channels.Author{User: "alice"}, At: time.Now(),
		})
		if err != nil {
			t.Fatal(err)
		}
		got, body := b.get(t, "/api/v1/tickets/TKT-1/_channels/threads/"+ch.Key.Name)
		head := decodeAs[v1.ChannelHead](t, body)
		if head.Channel.Session == nil || len(head.Channel.Session.Transitions) != n {
			t.Fatalf("head session = %+v, want %d transitions", head.Channel.Session, n)
		}
		if head.Actions.Transitions == nil {
			t.Fatal("_actions.transitions is null")
		}
		return got
	}
	small, large := headCost(1), headCost(10)
	if len(small.channel) == 0 || small.entity["GetRelation"] == 0 {
		t.Fatalf("a counter is not on the read path: %s", small)
	}
	if !small.equal(large) {
		t.Errorf("a head grows with the session:\n1 transition: %s\n10 transitions: %s", small, large)
	}
}

func TestChannelsBudget_List10vs50(t *testing.T) {
	if sessionThreads == channelTestRealtime {
		t.Fatal("sessionThreads did not add a session")
	}
	listCost := func(n int, yaml string) channelCost {
		b := newChannelBudgetWith(t, 0, yaml)
		anchor := channels.Anchor{ID: "TKT-1"}
		// Every thread has alice's marker and a newer message, so each
		// listed thread carries a read with unread messages.
		for i := range n {
			ch, err := b.ch.store.CreateMany(context.Background(), anchor, channels.NewChannel{
				Type: "threads", Title: fmt.Sprintf("thread %d", i), By: channels.Author{User: "alice"}, At: time.Now(),
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := b.ch.store.SetRead(context.Background(), ch.Key, readerAlice, 0, time.Now()); err != nil {
				t.Fatal(err)
			}
			if _, err := b.ch.store.Append(context.Background(), ch.Key, channels.NewMessage{
				Type: "text", Author: channels.Author{User: "bob"}, At: time.Now(), Props: map[string]any{"body": "x"},
			}); err != nil {
				t.Fatal(err)
			}
		}
		got, body := b.get(t, "/api/v1/tickets/TKT-1/_channels")
		for _, tl := range decodeAs[v1.ChannelList](t, body).Types {
			if tl.Type == "threads" && len(tl.Channels) != n {
				t.Fatalf("list holds %d threads, want %d", len(tl.Channels), n)
			}
			for _, c := range tl.Channels {
				if tl.Type == "threads" && (c.Read == nil || c.Read.Unread != 1) {
					t.Fatalf("thread %s read = %+v, want one unread", c.Name, c.Read)
				}
			}
			if tl.Type == "threads" && yaml == sessionThreads {
				if s := tl.Channels[0].Session; s == nil || s.DueAt == "" || len(s.Timers) != 1 ||
					len(s.Reminders) != 1 || s.Reminders[0].DueAt == "" {

					t.Fatalf("a listed session carries no due time: %+v", s)
				}
			}
		}
		return got
	}
	cost := func(n int) channelCost { return listCost(n, channelTestRealtime) }
	c10, c50 := cost(10), cost(50)
	if c10.entity["ListEntityHeaders"] == 0 || len(c10.channel) == 0 {
		t.Fatalf("a counter is not on the read path: %s", c10)
	}
	if c10.channel["Reads"] != 1 {
		t.Fatalf("a channel list reads the markers in %d calls, want 1: %s", c10.channel["Reads"], c10)
	}
	if !c10.equal(c50) {
		t.Errorf("a channel list grows with rows:\n10: %s\n50: %s", c10, c50)
	}
	// A session is read from the channel row: it costs no store call.
	if s10, s50 := listCost(10, sessionThreads), listCost(50, sessionThreads); !s10.equal(c10) || !s50.equal(c10) {
		t.Errorf("sessions change the list cost:\nwithout: %s\nwith 10: %s\nwith 50: %s", c10, s10, s50)
	}
}

// noticesCost is what a page costs alice when it holds n session notices
// whose outputs marks each created an entity: the created ids join the
// page's one batch resolve, as message refs do.
func noticesCost(t *testing.T, n int) channelCost {
	t.Helper()
	return noticesCostPadded(t, n, 0)
}

// noticesCostPadded is noticesCost over a store padded with pad tickets
// and pad features no notice names.
func noticesCostPadded(t *testing.T, n, pad int) channelCost {
	t.Helper()
	b := newChannelBudgetPadded(t, n, pad, channelTestRealtime, false)
	ctx := gateCtxFor(aliceCtx(), t, b.d)
	addr := realtime.RawAddress{EntityType: "ticket", Anchor: "TKT-1", Type: "incident"}
	if _, err := b.ch.svc.Post(ctx, addr, realtime.PostInput{
		Type: "note", Props: map[string]any{"body": "x"},
	}); err != nil {
		t.Fatal(err)
	}
	key := channels.Key{Anchor: channels.Anchor{ID: "TKT-1"}, Type: "incident"}
	alice := channels.Author{User: "alice", Tool: "data-entry"}
	at := time.Now()
	for i := range n {
		from, to := "detected", "contained"
		if i%2 == 1 {
			from, to = to, from
		}
		outcome := &channels.SessionOutcome{}
		if _, err := b.ch.store.Append(context.Background(), key, channels.NewMessage{
			Type: "note", Author: alice, At: at, Props: map[string]any{"body": "x"},
			Session: &channels.SessionStep{
				Decide: func(channels.Channel) (channels.SessionMove, bool) {
					return channels.SessionMove{From: from, To: to}, true
				},
				NoticeType: "session", NoticeBy: channels.Author{User: "system:realtime"},
				TriggeredBy: "session:incident", Outcome: outcome,
				Due: func(channels.Channel) channels.SessionSchedule { return channels.SessionSchedule{} },
				Mark: func(channels.SessionMove) *channels.Action {
					return &channels.Action{PendingAt: at.Add(time.Hour), Outputs: &channels.OutputMark{
						Writer: alice, Attempt: 1, Claim: "a", ClaimedAt: at,
					}}
				},
			},
		}); err != nil {
			t.Fatal(err)
		}
		notice, err := b.ch.store.Get(context.Background(), key, outcome.Notice)
		if err != nil {
			t.Fatal(err)
		}
		done := *notice.Action
		done.Status = channels.ActionDone
		done.Outputs = notice.Action.Outputs.Clone()
		typ := "ticket"
		if i%2 == 1 {
			typ = "feature"
		}
		done.Outputs.Results = []channels.OutputResult{{
			Kind: channels.OutputKindCreate, Status: channels.OutputDone,
			Entity: &channels.Promoted{ID: budgetRef(i), Type: typ},
		}}
		if _, err := b.ch.store.SetAction(context.Background(), key, notice.Seq, channels.OutputsAction,
			channels.ActionPending, done); err != nil {
			t.Fatal(err)
		}
	}
	got, body := b.get(t, fmt.Sprintf("/api/v1/tickets/TKT-1/_channels/incident/messages?limit=%d", 2*n+1))
	page := decodeAs[v1.MessagePage](t, body)
	seen := 0
	for _, m := range page.Messages {
		if m.Outputs == nil {
			continue
		}
		ref := m.Outputs.Results[0].Entity
		if seen%2 == 0 {
			if ref.ID != budgetRef(seen) || ref.Title == "" {
				t.Fatalf("notice %d: readable entity = %+v, want %s with a title", m.Seq, ref, budgetRef(seen))
			}
		} else if ref.ID != "" || !ref.Restricted {
			t.Fatalf("notice %d: hidden entity = %+v, want only restricted", m.Seq, ref)
		}
		seen++
	}
	if seen != n {
		t.Fatalf("page holds %d notices with outputs, want %d", seen, n)
	}
	return got
}

// TestChannelsBudget_NoticeOutputs10vs50 pins that a page of notices
// naming created entities costs the same at 10 notices as at 50.
func TestChannelsBudget_NoticeOutputs10vs50(t *testing.T) {
	c10, c50 := noticesCost(t, 10), noticesCost(t, 50)
	if c10.entity["ListEntityHeaders"] == 0 {
		t.Fatalf("the created refs are not resolved in a batch: %s", c10)
	}
	if !c10.equal(c50) {
		t.Errorf("a notice page grows with rows:\n10: %s\n50: %s", c10, c50)
	}
}

// TestChannelsBudget_ListBusy10vs50 pins AC 6 of TKT-21G6JS: a page of 10
// rows and one of 50, each row with a busy channel, cost the same reads.
// The rows are on two faces of a face-anchored type, and half the channels
// deny alice the read, so a per-row read or a per-row fallback for a
// denied channel would show. ListWaiting runs once, with the page's
// anchors.
func TestChannelsBudget_ListBusy10vs50(t *testing.T) {
	cost := func(n int) channelCost {
		e := seedBusyPages(t, n)
		e.counting.Reset()
		e.chans.reset()
		resp, _ := e.list(t, "alice", "/api/v1/pages?world=published&busy=facerun&per_page=100")
		got := channelCost{entity: e.counting.Calls(), channel: e.chans.snapshot(), rows: e.counting.Cost()}
		if len(resp.Data) != n {
			t.Fatalf("%d rows, want %d", len(resp.Data), n)
		}
		faces := map[entity.Face]int{}
		for i, row := range busyOrdered(resp) {
			faces[row.face]++
			want := 0
			if i%4 < 2 {
				want = 1
			}
			if len(row.busy) != want {
				t.Fatalf("%s: %d busy entries, want %d", row.id, len(row.busy), want)
			}
		}
		if faces["published"] != n/2 || faces["draft"] != n/2 {
			t.Fatalf("rows per face = %v, want %d on each", faces, n/2)
		}
		if got.channel["ListWaiting"] != 1 || len(e.chans.anchors) != n {
			t.Fatalf("ListWaiting ran %d times over %d anchors, want once over %d",
				got.channel["ListWaiting"], len(e.chans.anchors), n)
		}
		return got
	}
	c10, c50 := cost(10), cost(50)
	if c10.entity["ListEntityHeaders"]+c10.entity["GetEntities"]+c10.entity["ListEntities"] == 0 {
		t.Fatalf("the entity counter is not on the busy read path: %s", c10)
	}
	if !c10.equal(c50) {
		t.Errorf("a busy list grows with rows:\n10: %s\n50: %s", c10, c50)
	}
}

// busyRow is one row of a busy list: its id, the face it shows and its
// `_busy`.
type busyRow struct {
	id   string
	face entity.Face
	busy []v1.BusyChannel
}

// busyOrdered returns the rows of resp by page number.
func busyOrdered(resp v1.ListResponse) []busyRow {
	out := make([]busyRow, 0, len(resp.Data))
	for _, row := range resp.Data {
		face := entity.Face("")
		if _, f, ok := strings.Cut(row.Self, "@"); ok {
			face = entity.Face(f)
		}
		out = append(out, busyRow{id: row.ID, face: face, busy: row.Busy})
	}
	slices.SortFunc(out, func(a, b busyRow) int { return strings.Compare(a.id, b.id) })
	return out
}
