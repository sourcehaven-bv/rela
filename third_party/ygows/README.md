# ygows

A fork of the WebSocket relay in
[ygo](https://github.com/reearth/ygo) `provider/websocket` v1.67.0, with
the internal packages it needs (`relaylane`, `roomname`, `updatecheck`). The
upstream `crdt`, `sync`, `awareness`, `encoding`, `persistence` and `cluster`
packages are still imported from `github.com/reearth/ygo`. The code is under
the upstream MIT licence in `LICENSE`.

rela forked the relay because the relay owns the WebSocket, and the host
needs to decide what each connection may put in its awareness state
(TKT-6NPNITP).

## Hocuspocus sync status

Rela leaves `StoredAck` and `AwarenessWhileReadOnly` disabled. A positive
acknowledgement reports application to the room, without a durability
guarantee. Read-only viewers cannot publish presence.

With `Server.HocuspocusFraming` set and `StoredAck` off, the server answers
every SyncStep2 or Update the client sends under Sync (tag 0) or
SyncReply (tag 4) with one
SyncStatus (tag 8) frame, in the order the frames arrived, so the
`@hocuspocus/provider` unsynced-changes count drops for each update the room
applied:

- **1** when the room fully applied the update.
- **0** when it did not. An update that overflows `MaxPendingItems` is refused
  before it changes the room. An update that fails to decode partway still sends
  the changes the room kept, including newly parked entries, to the other
  peers. A partial cluster update also reaches local peers, even when the
  retained part exceeds `MaxUpdateBytes`. If an optional
  `MaxIntegrateScan` limit stops an update after partial integration, the
  server broadcasts what landed and requests the rest via SyncStep1.
  The default is unlimited.
- **Read-only connection:** an Update gets 0, and a SyncStep2 gets 1 only when the room already holds everything in it.
- **A sync frame that does not decode** gets no SyncStatus: the server closes
  the connection with 1002 (protocol error) and handles no later frame from it.

## Changes from upstream

- The server embeds `roomLifecycle` for room eviction and closure. It holds
  the room maps and lock in `roomRegistry`, the relay lanes in `relayOutbound`,
  and the logger, hooks and idle options. Use `NewServer()` and assign
  promoted fields such as `srv.Logger` and `srv.OnInject` after construction.
- The other server options are grouped in `MessageLimits`, `WriteQueueOptions`,
  `PersistenceOptions` and `AwarenessLimits`. Keep new upstream options and
  methods with the group that owns the state.
- Each peer embeds an `ackQueue` for pending SyncStatus answers and their
  deadline timer. The queue uses the peer's existing write lock for backpressure.

- `ConnectionConfig.StampAwareness` rewrites every non-null awareness state
  a connection sends, before the room applies or forwards it
  (`presence.go`). rela uses it to label a cursor with the authenticated
  principal.
- A connection may not change or remove a live awareness client that another
  connection, or another node, answers for (`peer.go`, `ownerAdmits`).
  Presence relayed from another node through `cluster.Relay` is not stamped
  again: the trust boundary is that node, which stamped it on arrival.
- `ConnectionConfig.Owner` binds each awareness client id to the owner that
  first made it live, for the room's lifetime. Only connections with that
  owner may change or remove it, so a reconnecting tab keeps its cursor.
  A peer without an owner keeps the rule above.
- A read-only connection may not send a BroadcastStateless frame to other
  peers. The awareness echo test therefore queries the room from the other
  peer after the sender gets its reply. A broadcast marker from a read-only
  sender would itself be dropped. The viewer tests from v1.67.0 wait for
  the viewer's reply and use a separate writable peer for the marker.
  They also check that the viewer cannot replace the editor's presence.
- An in-band auth frame (`OnTokenAuth`) may replace a connection's stamp but
  never remove it.
- Import paths point at this directory. Upstream's Redis cluster test is
  left out, because rela does not depend on Redis.

Each change is marked `rela fork` in the code.

## Keeping the fork current

`govulncheck`, osv-scanner and Dependabot see the `github.com/reearth/ygo`
version in `go.mod`, not this fork. Two checks keep the fork visible
(TKT-IBT44K5, issue #2105).

- **Upstream release.** `UpstreamVersion` in `upstream.go` records the
  release the fork was taken from. `TestUpstreamVersion` fails when `go.mod`
  requires another ygo version. A Dependabot bump of ygo therefore fails CI
  and is not auto-merged.
- **Advisory.** The `ygows-advisories` job in
  `.github/workflows/security.yml` runs daily. It asks OSV for advisories on
  ygo at `UpstreamVersion` and keeps those that name an import path in a
  forked package (`provider/websocket`, `internal/relaylane`,
  `internal/roomname`, `internal/updatecheck`) or name no path at all. If
  any remain, it opens or updates the issue "ygows fork: OSV advisory on the
  forked ygo relay". The first clean run closes it.

### Re-syncing after an upstream release

1. Diff upstream `provider/websocket` and the three internal packages
   between `UpstreamVersion` and the new release.
2. Apply the upstream changes here, and keep every `rela fork` change listed
   above. Update this README if a change is no longer needed.
3. Set `UpstreamVersion` to the new release, in the same commit as the
   `go.mod` bump.
4. Run `go test -race ./third_party/ygows/...` and the co-editing tests in
   `internal/httpapi`.

### Triaging an advisory

- If upstream has fixed it, re-sync with the fixed release as above. The
  next run then queries the new version and closes the issue.
- If the fork is not affected, or the fix was ported here by hand, add the
  OSV id and the reason to `osv-ignore.txt`. Remove the entry once
  `UpstreamVersion` is past the affected range.

`scripts/ygows-advisories.sh` holds the filter, and
`scripts/ygows-advisories-test.sh` tests it in CI.
