package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
)

// Delta subscriptions (TKT-IA8DA1T). A list subscription with mode "delta"
// gets live:delta frames that carry the rows instead of live:changed. The
// replay worker parses the gated list body into an immutable liveRows that
// every subscription of the pair shares. The stream diffs it against what it
// sent before, a liveSent of row keys and hashes, so several rounds before a
// drain coalesce into one frame.
//
// A frame shows only what the subscriber's own GET returns: rows come from
// the gated, redacted replay, and remove names only keys this stream sent
// earlier. A hidden entity that appears or changes is never named.

// liveDeltaMaxBody caps the list body a delta replay keeps. A larger page
// falls back to live:changed and the client refetches.
const liveDeltaMaxBody = 1 << 20

const (
	liveModeNotify = "notify"
	liveModeDelta  = "delta"
)

// liveRows is one parsed list replay. A non-200 replay has a status and no
// rows. Immutable once built: the subscriptions of one pair share it, and a
// liveSent keeps its keys and hashes after the rows are dropped.
type liveRows struct {
	status   int
	keys     []string
	rows     map[string]json.RawMessage
	hashes   map[string][sha256.Size]byte
	head     json.RawMessage
	headHash [sha256.Size]byte
}

// liveSent is what a stream last sent for a delta subscription. Only that
// stream's goroutine reads or writes it.
type liveSent struct {
	status   int
	keys     []string
	hashes   map[string][sha256.Size]byte
	headHash [sha256.Size]byte
}

// liveDeltaFrame is the data of a live:delta frame. On a reset the client
// replaces its rows with Rows in Order; Rows and Order are absent when the
// page is empty or the status is not 200.
type liveDeltaFrame struct {
	Key    string            `json:"key"`
	Reset  bool              `json:"reset,omitempty"`
	Status int               `json:"status,omitempty"`
	Rows   []json.RawMessage `json:"rows,omitempty"`
	Remove []string          `json:"remove,omitempty"`
	Order  []string          `json:"order,omitempty"`
	Head   json.RawMessage   `json:"head,omitempty"`
}

// rowIdentity is the part of a list row that names it. Self is the row's
// address (id@face on a faced type); ID is the fallback.
type rowIdentity struct {
	Self string `json:"_self"`
	ID   string `json:"id"`
}

// parseLiveRows parses a replayed list body. It returns nil when a 200 body
// is not a list envelope, a row has no key, two rows share one, or some rows
// carry _self and others do not; the subscription then falls back to
// live:changed.
func parseLiveRows(status int, body []byte) *liveRows {
	if status != http.StatusOK {
		return &liveRows{status: status}
	}
	var env map[string]json.RawMessage
	if err := json.Unmarshal(body, &env); err != nil {
		return nil
	}
	var data []json.RawMessage
	if err := json.Unmarshal(env["data"], &data); err != nil || data == nil {
		return nil
	}
	delete(env, "data")
	head, err := json.Marshal(env)
	if err != nil {
		return nil
	}
	lr := &liveRows{
		status: status, keys: make([]string, 0, len(data)), head: head, headHash: sha256.Sum256(head),
		rows: make(map[string]json.RawMessage, len(data)), hashes: make(map[string][sha256.Size]byte, len(data)),
	}
	bySelf := false
	for i, raw := range data {
		var id rowIdentity
		if err := json.Unmarshal(raw, &id); err != nil {
			return nil
		}
		if i == 0 {
			bySelf = id.Self != ""
		} else if bySelf != (id.Self != "") {
			return nil
		}
		key := id.Self
		if key == "" {
			key = id.ID
		}
		if _, dup := lr.rows[key]; key == "" || dup {
			return nil
		}
		lr.keys = append(lr.keys, key)
		lr.rows[key] = raw
		lr.hashes[key] = sha256.Sum256(raw)
	}
	return lr
}

// diffLiveRows returns the frame that takes a client from sent to latest,
// and what it holds after. A nil sent, a forced reset or a status change
// gives a reset. The frame is nil when nothing the client holds changed.
func diffLiveRows(key string, sent *liveSent, latest *liveRows, reset bool) (*liveDeltaFrame, *liveSent) {
	next := &liveSent{status: latest.status, keys: latest.keys, hashes: latest.hashes, headHash: latest.headHash}
	if reset || sent == nil || sent.status != latest.status {
		f := &liveDeltaFrame{Key: key, Reset: true, Status: latest.status, Order: latest.keys}
		if latest.status == http.StatusOK {
			f.Head = latest.head
		}
		for _, k := range latest.keys {
			f.Rows = append(f.Rows, latest.rows[k])
		}
		return f, next
	}
	f := &liveDeltaFrame{Key: key}
	for _, k := range latest.keys {
		if h, ok := sent.hashes[k]; !ok || h != latest.hashes[k] {
			f.Rows = append(f.Rows, latest.rows[k])
		}
	}
	for _, k := range sent.keys {
		if _, ok := latest.hashes[k]; !ok {
			f.Remove = append(f.Remove, k)
		}
	}
	if !slices.Equal(sent.keys, latest.keys) {
		f.Order = latest.keys
	}
	if sent.headHash != latest.headHash {
		f.Head = latest.head
	}
	if f.Rows == nil && f.Remove == nil && f.Order == nil && f.Head == nil {
		return nil, next
	}
	return f, next
}

// bodyCapture keeps up to liveDeltaMaxBody bytes of a replay body.
type bodyCapture struct {
	buf  bytes.Buffer
	over bool
}

func (b *bodyCapture) Write(p []byte) (int, error) {
	if b.over || b.buf.Len()+len(p) > liveDeltaMaxBody {
		b.over = true
		b.buf = bytes.Buffer{}
		return len(p), nil
	}
	return b.buf.Write(p)
}

// rows parses the captured body, or returns nil when it was over the cap.
func (b *bodyCapture) rows(status int) *liveRows {
	if b.over && status == http.StatusOK {
		return nil
	}
	return parseLiveRows(status, b.buf.Bytes())
}

// liveFrame is one frame a stream drain writes: live:changed for a notify
// subscription or a delta one that must refetch, else live:delta from rows.
type liveFrame struct {
	key   string
	sub   *liveSub
	rows  *liveRows
	reset bool
}

// commitDeltaLocked applies a finished replay to the delta subscription s of
// c under key: it stores the rows and marks a frame when the response moved
// or a reset is owed. A body it cannot diff asks for a refetch and owes a
// reset; while that reset is owed, an undiffable replay with the same hash
// stays quiet, because the client was already told. Callers hold c.mu.
func commitDeltaLocked(c *liveConn, key string, s *liveSub, res replayResult) {
	if res.rows == nil {
		if s.hash != res.hash || !s.needReset {
			s.needReset, s.refetch, s.latest = true, true, nil
			c.markChanged(key)
		}
		return
	}
	if s.hash != res.hash || s.needReset {
		s.latest = res.rows
		s.refetch = false
		c.markChanged(key)
	}
}

// liveDeltaMode checks a subscription's mode against its path. Delta mode
// is offered on the list shape only.
func liveDeltaMode(mode string, lp livePath) (bool, error) {
	switch mode {
	case "", liveModeNotify:
		return false, nil
	case liveModeDelta:
		if lp.shape != liveList {
			return false, errors.New("mode delta is only offered on a list path")
		}
		return true, nil
	default:
		return false, errors.New("mode must be notify or delta")
	}
}

// encodeLiveFrame returns the SSE event name and data of f. A delta frame
// diffs against and updates f.sub.sent, so only the stream goroutine that
// owns f.sub calls it. An empty diff returns no event.
func encodeLiveFrame(f liveFrame) (event string, data []byte) {
	if f.rows == nil {
		data, _ = json.Marshal(map[string]string{"key": f.key})
		return "live:changed", data
	}
	frame, next := diffLiveRows(f.key, f.sub.sent, f.rows, f.reset)
	f.sub.sent = next
	if frame == nil {
		return "", nil
	}
	data, _ = json.Marshal(frame)
	return "live:delta", data
}
