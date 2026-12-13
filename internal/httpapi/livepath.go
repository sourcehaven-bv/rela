package httpapi

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/channels"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/realtime"
)

// liveShape is the kind of GET resource a live subscription tracks.
type liveShape int

const (
	liveEntity       liveShape = iota + 1 // /api/v1/{plural}/{id}
	liveList                              // /api/v1/{plural}
	liveView                              // /api/v1/_views/{type}/{id}
	livePresence                          // /api/v1/{plural}/{id}/_presence
	liveChannels                          // /api/v1/{plural}/{id}/_channels
	liveChannel                           // /api/v1/{plural}/{id}/_channels/{type}[/{name}]
	liveInbox                             // /api/v1/_inbox
	liveInboxSummary                      // /api/v1/_inbox/summary
	liveGantt                             // /api/v1/_gantts/{name}
	liveRouteShape                        // a read route of livepath_routes.go
)

// livePath is a subscription path parsed into checked parts. The replay URL
// is rebuilt from these parts by [livePath.String], never taken from the
// client, so a subscription can only ever reach the read handlers named
// here and in livepath_routes.go.
type livePath struct {
	shape  liveShape
	plural string // entity, list and presence
	typ    string // view: the entry entity's type
	id     string // entity, view, presence and channel
	chtype string // channel: the channel type
	name   string // channel: the channel name, empty for cardinality one
	gantt  string // gantt: the configured gantt's name
	// route holds the checked segments after /api/v1/ of a route shape;
	// heavy marks a route shape under the diagram caps.
	route []string
	heavy bool
	// wakeTopic is the wake topic a route's path names (live_wakes.go).
	wakeTopic string
	query     url.Values
}

// Query keys each shape accepts. They mirror what the SPA sends: getEntity
// and fetchView in frontend/src/api, and ListParams in
// frontend/src/types/entity.ts. A key outside the set is refused rather than
// passed on, so a subscription cannot ask a read handler for anything the
// SPA does not.
//
// The list's free-text q is deliberately absent. It queries the unscoped
// searcher with a hit cap and gates the hits afterwards, so a hidden write can
// push a visible row out of the result; a live frame would turn that into a
// timed signal. The MCP watch tool refuses search_entities for the same reason.
var (
	liveEntityKeys = keySet("include", "fields", "world")
	liveViewKeys   = keySet("world", "view")
	// livePresenceKeys, liveChannelsKeys and liveChannelKeys accept `world`
	// only as the default world's name: attachWorld refuses any other world
	// on these routes with world_unsupported, since the address names the
	// face (worldCapablePath). The channel list also filters on state.
	livePresenceKeys = keySet("world")
	liveChannelsKeys = keySet("state", "world")
	liveChannelKeys  = keySet("world")
	// liveInboxKeys are the inbox page's keys. cursor is refused: a later
	// page is positioned by a cursor from an earlier answer, and a frame on
	// it would add nothing the first page does not show. The summary takes
	// no key.
	liveInboxKeys = keySet("limit", "kinds")
	// liveGanttKeys are the keys the gantt route reads, plus filter[...].
	// q is safe here, unlike on a list: the gantt matches it in Go over the
	// gated, redacted rows (applyGanttUserQuery).
	liveGanttKeys = keySet("root", "q", "world")
	liveListKeys  = keySet(
		"page", "per_page", "cursor", "sort", "fields", "field_verdicts", "include", "comment_counts", "busy",
		"world", "list_id", "kanban_id", "query_scope", "scope_page", "scope_tab", "anchor",
		"relation", "direction", "group_by", "per_group", "query_id", "via", "context",
	)
	// liveFilterKey matches the list filter parameters, filter[prop] and
	// filter[prop][op]. The list handler validates the property and operator.
	liveFilterKey = regexp.MustCompile(`^filter\[[A-Za-z0-9_.-]+\](\[[a-z_]+\])?$`)
	// liveQueryParamKey matches a declared param of a named query, p.<name>.
	// The list handler refuses a name the query does not declare.
	liveQueryParamKey = regexp.MustCompile(`^p\.[a-z][a-z0-9_]{0,63}$`)
)

func keySet(keys ...string) map[string]bool {
	m := make(map[string]bool, len(keys))
	for _, k := range keys {
		m[k] = true
	}
	return m
}

var errLivePath = errors.New("unsupported subscription path")

// parseLivePath parses raw, a relative GET URL the client subscribes to.
// meta supplies the plural names that may appear. Every rejection wraps
// errLivePath and says why; the reasons name only the client's own input.
func parseLivePath(raw string, meta *metamodel.Metamodel) (livePath, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return livePath{}, fmt.Errorf("%w: %w", errLivePath, err)
	}
	if u.Scheme != "" || u.Host != "" || u.User != nil || u.Opaque != "" || u.Fragment != "" {
		return livePath{}, fmt.Errorf("%w: must be a relative path", errLivePath)
	}
	if u.RawPath != "" {
		return livePath{}, fmt.Errorf("%w: escaped characters in path", errLivePath)
	}
	if u.Path != path.Clean(u.Path) {
		return livePath{}, fmt.Errorf("%w: path is not clean", errLivePath)
	}
	rest, ok := strings.CutPrefix(u.Path, "/api/v1/")
	if !ok {
		return livePath{}, fmt.Errorf("%w: must start with /api/v1/", errLivePath)
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return livePath{}, fmt.Errorf("%w: %w", errLivePath, err)
	}

	segs := strings.Split(rest, "/")
	if lp, rt, ok, rerr := liveRouteOf(segs, meta); ok {
		if rerr != nil {
			return livePath{}, rerr
		}
		if lp.query, rerr = liveRouteQuery(query, rt); rerr != nil {
			return livePath{}, rerr
		}
		lp.heavy = rt.heavy || rt.heavyWhen != nil && rt.heavyWhen(lp.query)
		return lp, nil
	}
	lp, allowed, err := liveShapeOf(segs, meta)
	if err != nil {
		return livePath{}, err
	}
	if lp.shape == liveGantt {
		lp.query, err = liveGanttQuery(query, allowed)
		if err != nil {
			return livePath{}, err
		}
		return lp, nil
	}
	if lp.isInbox() {
		lp.query, err = liveInboxQuery(query, allowed)
		if err != nil {
			return livePath{}, err
		}
		return lp, nil
	}

	for k := range query {
		listKey := lp.shape == liveList && (liveFilterKey.MatchString(k) || liveQueryParamKey.MatchString(k))
		if !allowed[k] && !listKey {
			return livePath{}, fmt.Errorf("%w: query parameter %q is not accepted", errLivePath, k)
		}
	}
	if query.Has(groupByParam) && query.Has("cursor") {
		return livePath{}, fmt.Errorf("%w: cursor with group_by; page a group with an eq filter", errLivePath)
	}
	lp.query = query
	return lp, nil
}

// liveShapeOf parses the path segments after /api/v1/ into a shape and the
// query keys it accepts.
func liveShapeOf(segs []string, meta *metamodel.Metamodel) (livePath, map[string]bool, error) {
	switch {
	case len(segs) == 1 && segs[0] == "_inbox":
		return livePath{shape: liveInbox}, liveInboxKeys, nil
	case len(segs) == 2 && segs[0] == "_inbox" && segs[1] == "summary":
		return livePath{shape: liveInboxSummary}, nil, nil
	case len(segs) == 2 && segs[0] == "_gantts":
		if !isSafePathSegment(segs[1]) {
			return livePath{}, nil, fmt.Errorf("%w: invalid gantt name", errLivePath)
		}
		return livePath{shape: liveGantt, gantt: segs[1]}, liveGanttKeys, nil
	case len(segs) == 3 && segs[0] == "_views":
		if !isSafePathSegment(segs[1]) || !meta.HasEntityType(segs[1]) {
			return livePath{}, nil, fmt.Errorf("%w: unknown view entity type", errLivePath)
		}
		if err := checkLiveID(segs[2]); err != nil {
			return livePath{}, nil, err
		}
		return livePath{shape: liveView, typ: segs[1], id: segs[2]}, liveViewKeys, nil
	case len(segs) >= 3 && segs[2] == channelsSegment:
		return liveChannelShape(segs, meta)
	case len(segs) == 3 && segs[2] == "_presence":
		if err := checkLivePlural(segs[0], meta); err != nil {
			return livePath{}, nil, err
		}
		if err := checkLiveID(segs[1]); err != nil {
			return livePath{}, nil, err
		}
		if err := checkPresenceFace(segs[0], segs[1], meta); err != nil {
			return livePath{}, nil, err
		}
		return livePath{shape: livePresence, plural: segs[0], id: segs[1]}, livePresenceKeys, nil
	case len(segs) == 1 || len(segs) == 2:
		if err := checkLivePlural(segs[0], meta); err != nil {
			return livePath{}, nil, err
		}
		if len(segs) == 1 {
			return livePath{shape: liveList, plural: segs[0]}, liveListKeys, nil
		}
		if err := checkLiveID(segs[1]); err != nil {
			return livePath{}, nil, err
		}
		return livePath{shape: liveEntity, plural: segs[0], id: segs[1]}, liveEntityKeys, nil
	default:
		return livePath{}, nil, fmt.Errorf("%w: not an entity, list, view, presence, channel, inbox, gantt "+
			"or live route", errLivePath)
	}
}

// liveInboxQuery checks the query of an inbox path and returns it in
// canonical form: each key in allowed at most once, limit and kinds valid
// as the inbox route reads them, limit written without leading zeros and
// kinds sorted without duplicates. Equal requests therefore rebuild one
// URL, and share one replay.
func liveInboxQuery(query url.Values, allowed map[string]bool) (url.Values, error) {
	out := url.Values{}
	for k, vs := range query {
		if !allowed[k] {
			return nil, fmt.Errorf("%w: query parameter %q is not accepted", errLivePath, k)
		}
		if len(vs) != 1 {
			return nil, fmt.Errorf("%w: query parameter %q is repeated", errLivePath, k)
		}
	}
	if query.Has("limit") {
		n, err := strconv.Atoi(query.Get("limit"))
		if err != nil || realtime.CheckInboxLimit(n) != nil {
			return nil, fmt.Errorf("%w: limit must be a whole number from 1 to %d", errLivePath, realtime.MaxInboxLimit)
		}
		out.Set("limit", strconv.Itoa(n))
	}
	if query.Has("kinds") {
		kinds := strings.Split(query.Get("kinds"), ",")
		if realtime.CheckInboxKinds(kinds) != nil {
			return nil, fmt.Errorf("%w: kinds must be a comma list of %s, %s, %s and %s", errLivePath,
				realtime.InboxKindWaiting, realtime.InboxKindUnread, realtime.InboxKindMention, realtime.InboxKindReply)
		}
		slices.Sort(kinds)
		out.Set("kinds", strings.Join(slices.Compact(kinds), ","))
	}
	return out, nil
}

// liveGanttQuery checks the query of a gantt path and returns it in
// canonical form. Each key appears at most once, an empty value is dropped
// as the route ignores it, and root must be an entity address. Equal
// requests therefore rebuild one URL and share one replay. The trim and the
// drop mirror parseGanttUserQuery.
func liveGanttQuery(query url.Values, allowed map[string]bool) (url.Values, error) {
	out := url.Values{}
	for k, vs := range query {
		if !allowed[k] && !liveFilterKey.MatchString(k) {
			return nil, fmt.Errorf("%w: query parameter %q is not accepted", errLivePath, k)
		}
		if len(vs) != 1 {
			return nil, fmt.Errorf("%w: query parameter %q is repeated", errLivePath, k)
		}
		v := vs[0]
		if k == "q" {
			v = strings.TrimSpace(v)
		}
		if v == "" {
			continue
		}
		if k == "root" {
			if err := checkLiveID(v); err != nil {
				return nil, fmt.Errorf("%w: root must be an entity id", errLivePath)
			}
		}
		out.Set(k, v)
	}
	return out, nil
}

// namedChannelSegs is the segment count of a named channel head,
// {plural}/{id}/_channels/{type}/{name}, the longest live channel shape.
const namedChannelSegs = 5

// liveChannelShape parses {plural}/{id}/_channels[/{type}[/{name}]]. The
// channel head and the channel list are the only live channel shapes: a
// client that gets a frame for a head fetches messages?after_rev= itself,
// so a messages path is refused. Parsing is structural, as in the channel
// routes: a minted name is 13 base36 digits and is never `messages`, so
// `messages` after a type is the messages path, while a channel type named
// `messages` is a head like any other.
func liveChannelShape(segs []string, meta *metamodel.Metamodel) (livePath, map[string]bool, error) {
	if err := checkLivePlural(segs[0], meta); err != nil {
		return livePath{}, nil, err
	}
	if err := checkLiveID(segs[1]); err != nil {
		return livePath{}, nil, err
	}
	lp := livePath{shape: liveChannels, plural: segs[0], id: segs[1]}
	if len(segs) == 3 {
		return lp, liveChannelsKeys, nil
	}
	if len(segs) > namedChannelSegs || len(segs) == namedChannelSegs && segs[4] == messagesSegment {
		return livePath{}, nil, fmt.Errorf("%w: subscribe to the channel head, not to its messages", errLivePath)
	}
	lp.shape, lp.chtype = liveChannel, segs[3]
	if len(segs) == namedChannelSegs {
		lp.name = segs[4]
	}
	addr, err := entity.ParseAddress(lp.id)
	if err != nil {
		// coverage-ignore: checkLiveID accepted lp.id.
		return livePath{}, nil, fmt.Errorf("%w: invalid entity id", errLivePath)
	}
	ref, _ := addr.Named()
	key := channels.Key{Anchor: channels.Anchor{ID: addr.ID(), Face: ref.Face}, Type: lp.chtype, Name: lp.name}
	if key.Validate() != nil {
		return livePath{}, nil, fmt.Errorf("%w: invalid channel type or name", errLivePath)
	}
	return lp, liveChannelKeys, nil
}

// checkLivePlural accepts the plural of an entity type.
func checkLivePlural(seg string, meta *metamodel.Metamodel) error {
	if strings.HasPrefix(seg, "_") || entityTypeForPlural(meta, seg) == "" {
		return fmt.Errorf("%w: not an entity collection", errLivePath)
	}
	return nil
}

// checkLiveID accepts an entity address ("ID" or "ID@face") and refuses a
// segment that names a sub-resource, such as _export or _history.
func checkLiveID(seg string) error {
	if strings.HasPrefix(seg, "_") {
		return fmt.Errorf("%w: not an entity id", errLivePath)
	}
	if _, err := entity.ParseAddress(seg); err != nil {
		return fmt.Errorf("%w: invalid entity id", errLivePath)
	}
	return nil
}

// checkPresenceFace refuses a bare id on a type that declares faces.
// Presence is per face, and the presence route answers such an address with
// `face_required`, so the subscription could never join. Which types have
// faces is in the metamodel, which is not a secret.
func checkPresenceFace(plural, seg string, meta *metamodel.Metamodel) error {
	addr, err := entity.ParseAddress(seg)
	if err != nil {
		// coverage-ignore: checkLiveID accepted seg.
		return fmt.Errorf("%w: invalid entity id", errLivePath)
	}
	if _, named := addr.Named(); named || len(meta.Entities[entityTypeForPlural(meta, plural)].Faces) == 0 {
		return nil
	}
	return fmt.Errorf("%w: this type has faces; a presence path names one (ID@face)", errLivePath)
}

// String is the replay URL, rebuilt from the parsed parts.
func (lp livePath) String() string {
	var p string
	switch lp.shape {
	case liveEntity:
		p = "/api/v1/" + url.PathEscape(lp.plural) + "/" + url.PathEscape(lp.id)
	case liveList:
		p = "/api/v1/" + url.PathEscape(lp.plural)
	case liveView:
		p = "/api/v1/_views/" + url.PathEscape(lp.typ) + "/" + url.PathEscape(lp.id)
	case livePresence:
		p = "/api/v1/" + url.PathEscape(lp.plural) + "/" + url.PathEscape(lp.id) + "/_presence"
	case liveInbox:
		p = inboxPath
	case liveInboxSummary:
		p = inboxSummaryPath
	case liveGantt:
		p = "/api/v1/_gantts/" + url.PathEscape(lp.gantt)
	case liveRouteShape:
		p = lp.routeString()
	case liveChannels, liveChannel:
		p = "/api/v1/" + url.PathEscape(lp.plural) + "/" + url.PathEscape(lp.id) + "/" + channelsSegment
		if lp.chtype != "" {
			p += "/" + url.PathEscape(lp.chtype)
		}
		if lp.name != "" {
			p += "/" + url.PathEscape(lp.name)
		}
	}
	if q := lp.query.Encode(); q != "" {
		p += "?" + q
	}
	return p
}

// presenceID is the entity id a presence subscription names, without its
// face, or "" for every other shape. A replay may join presence only for the
// entity with this id (M4).
func (lp livePath) presenceID() string {
	if lp.shape != livePresence {
		return ""
	}
	addr, err := entity.ParseAddress(lp.id)
	if err != nil {
		// coverage-ignore: parseLivePath accepted lp.id through checkLiveID.
		return ""
	}
	return addr.ID()
}

// isChannel reports whether lp is a channel head or channel list. Such a
// subscription is replayed by a topic round over the channels that changed.
func (lp livePath) isChannel() bool { return lp.shape == liveChannels || lp.shape == liveChannel }

// isInbox reports whether lp is the inbox page or its summary. Such a
// subscription is replayed when a durable channel change, a moved marker
// of its reader or a post that addresses its principal can move it, on
// the inbox grid (see live_inbox.go).
func (lp livePath) isInbox() bool { return lp.shape == liveInbox || lp.shape == liveInboxSummary }

// busyType is the channel type a list path asks busy state for, as
// wantBusy reads it, or "" for a list without busy and every other shape.
// Such a subscription is replayed when a channel move can change its
// `_busy` (see live_busy.go).
func (lp livePath) busyType() string {
	if lp.shape != liveList {
		return ""
	}
	return wantBusy(lp.query)
}
