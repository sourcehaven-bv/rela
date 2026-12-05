---
id: RES-WDDSZRT
type: research
title: Mail client via an IMAP/SMTP bridge on remote sync
summary: Run a separate bridge that speaks IMAP/SMTP and exposes a remote-sync-compatible API; convert mail to markdown on ingest; evict is not delete; fix the remote-sync gaps (cursor, notifications, refetch) as general features.
status: done
---

## Problem

Can rela be a mail client for one person or a team, with an external provider
doing the mail server work? The goal is mail linked to the work it is about
(projects, tickets, contacts), not a Gmail replacement.

## Context

What rela has today:

- **Inbound:** declarative webhooks (`docs/webhooks.md`) and request-scoped
actions can create entities from a provider's inbound-mail POST. They do not
handle arrays or files, and rela does not authenticate the sender.
- **Outbound:** `mail.send` over SMTP, HTTP or a script transport, with a
recipient allowlist. `mail.Message` has no From, Cc, Bcc, Reply-To,
`Message-ID`, `In-Reply-To`, `References` or file attachments. The outbox is in
memory and loses mail on restart.
- **Remote sync** (`docs/remote-sync.md`, `docs/remote-sync-two-way.md`):
rela pulls from and pushes to another rela-compatible API, with a ledger,
conflict rules, `on_gone`, `max_gone` and an audited write path.

No IMAP or JMAP support exists.

## Options

### A. Provider webhooks into rela, `mail.send` out

Inbound through a webhook or action; outbound through an extended
`mail.Message`.

- Pro: no new service.
- Con: no read/flag/folder sync back to the mailbox; rela must grow
threading headers, attachments and a durable outbox; push-only providers.

### B. Native IMAP/JMAP/SMTP inside rela

- Pro: one binary.
- Con: protocol code, long-lived connections and mail credentials inside
the rela process and its ACL surface. Large, and couples rela to mail.

### C. Bridge service exposing a remote-sync surface (recommended)

A separate service speaks IMAP (later JMAP) and SMTP to the provider and exposes
the subset of rela's REST API that remote sync uses. rela declares it in
`remotes.yaml` with `push: true`.

- A new message is pulled as a `message` entity.
- Read, flag and archive are field changes pushed back.
- Sending: create a `message` with `status: send`; the bridge sends it and
sets `sent` or `failed`. MIME, threading headers and retries stay in the bridge,
so rela's outbound gaps do not matter.
- Pro: no mail protocol or mail credential in rela; reuses the audited sync
write path; the improvements it needs (below) help every remote.
- Con: a second process to run; sync must cope with mail volume.

## Recommendation

Option C. Build the bridge first against remote sync as it is, inbox only, to
measure whether sync holds at mail volume before changing rela.

### What the bridge must serve

Remote sync is not a plain REST client. A pull first runs set reconciliation on
`POST /api/v1/_reconcile` (`internal/reconwire`): range fingerprints and per-row
view hashes, which are rela's canonical digests (`internal/canonical`,
`internal/reconcile`). It then reads `_schema` and per-entity GETs, and a push
uses PATCH/POST with ETags.

A bridge must produce view hashes byte-identical to rela's, so it needs those
packages. They are `internal/`, which decides where it lives:

- **`cmd/rela-mailbridge` in this repo:** imports them directly. Cheapest.
- **Separate repo:** needs them moved to `pkg/` as a supported protocol.
- **Bridge = small rela instance:** the bridge runs rela's own server over a
private store and an IMAP sync job writes into it. Every route, ETag and hash is
rela's by construction; the bridge is mostly the IMAP job.

### Gaps in remote sync

| Gap | Effect on mail | Direction |
|---|---|---|
| No push or change cursor; each pull compares both sides | Cost grows with mailbox size | A `since` cursor on the list API, plus an optional change notification |
| `every` floor of 5 minutes | Mail arrives late | A notification that triggers a pull |
| `max_gone` (default 10) holds bulk disappearances | Bulk archive or evict stalls | Evict is not "gone" (see below); raise per remote |
| Attachments not synced | No files | Fetch on demand from the bridge, stored as `file` properties |
| A deleted row stays deleted on later pulls | Evicted mail cannot come back | An explicit "evict" state that allows refetch |
| `max_rows` 100,000 | Large mailboxes | The bridge exposes a window (recent N days plus linked) |

### HTML to markdown on ingest

The bridge converts every body to markdown before rela sees it. rela never
renders mail HTML.

- Prefer the `text/plain` part; convert `text/html` only when it is the only
part.
- Drop images, remote resources and tracking pixels; keep `http`, `https`
and `mailto` link targets visible.
- Fold quoted reply chains and signatures.
- rela still sanitises the markdown on write, as for webhooks.
- Keep the raw message at the bridge (or the provider) for "open original".

### Evict versus delete

Removing mail from the graph must not delete it at the provider.

- **Evict:** remove locally by retention rule; refetchable. Not sent to the
bridge as a delete.
- **Delete:** an explicit user action, sent with `send_deletes`.

Mail linked to another entity is exempt from eviction. This drives general
features: retention rules per type and partial sync windows.

## Threat model

Assets: mail credentials, mail content (personal data), the ability to send as
the user, the integrity of entities.

| # | Threat | Mitigation |
|---|---|---|
| T1 | Bridge leaks the IMAP/SMTP credential | Credential only in the bridge, from a secret file or env; never sent to rela; app passwords or OAuth tokens scoped to mail; bridge logs never print it |
| T2 | Anyone who reaches the bridge reads all mail | Bridge listens on loopback by default; requires a bearer token that rela holds as `remote_credential.*`; TLS when not on loopback |
| T3 | A rela user or script makes the bridge send mail as the owner | Sending is a separate, later phase. It will need a permission on `status: send`, a recipient allowlist in the bridge, rate limits, and an audit row in rela and the bridge |
| T4 | Inbound mail carries active content (HTML, scripts, tracking, `javascript:` links) | HTML converted to markdown in the bridge; rela sanitises again on write; no remote images |
| T5 | Header injection or spoofed sender | Headers parsed by a MIME library; CR/LF stripped in every field; `from` is shown as the claimed address, not a verified identity; provider SPF/DKIM verdict stored when available |
| T6 | Malformed or huge messages exhaust the bridge or rela | Size cap per message; body truncation marked; parse errors skip the message and log it |
| T7 | Pulled mail is readable by too many rela users | `message` gets its own `acl.yaml` rules; one mailbox per owner; the pull runs as a principal that only writes `message` |
| T8 | Mail persists after the user wants it gone (GDPR, leaks) | Prefer the sqlite or postgres backend so mail is not in git history; evict removes content; `history-purge` for versioned rows; the bridge keeps no copy beyond its sync state |
| T9 | Bridge pushes data into rela that rewrites other entities | The bridge writes only through rela's API as its principal; the pull maps only `message` fields; ids are assigned by rela |
| T10 | Message-ID collisions forge threading | Thread by `References`/`In-Reply-To` within one mailbox only; ids are hashed with the mailbox |

## First slice

One IMAP account, INBOX only, read-only: the bridge pulls into a `message` type
(subject, from, to, date, message_id, thread_key, markdown body). No push, no
sending.

## Design review (2026-12-05)

| # | Severity | Finding | Resolution in the plan |
|---|---|---|---|
| D1 | significant | No library survey | Use `github.com/emersion/go-imap/v2` (client), `github.com/emersion/go-message` (MIME, charsets), `github.com/JohannesKaufmann/html-to-markdown/v2` (HTML only when no text part). No hand-written MIME or IMAP parsing |
| D2 | significant | Identity across UIDVALIDITY resets undefined; a reset would duplicate the inbox | Row id = hash of (account, Message-ID). Missing Message-ID: hash of (account, Date, From, Subject, body digest). UID is only a fetch cursor and is reset with UIDVALIDITY |
| D3 | significant | T8 says the bridge keeps no copy, but the "bridge = rela instance" option stores all mail | Whichever option is chosen, the bridge store is a cache with the same retention as rela; T8 is reworded to "keeps only its window" |
| D4 | significant | Charset and encoding edge cases (8bit, unknown charsets, NUL, huge lines) | Decode with go-message charset; unknown charset is kept as replacement characters and marked; NUL stripped; body capped at 1 MiB with a visible truncation note |
| D5 | minor | `thread_key` algorithm unspecified | First id in `References`, else `In-Reply-To`, else own Message-ID, hashed with the account. No subject matching |
| D6 | minor | No acceptance criteria for the slice | AC1 INBOX messages appear as `message` rows with markdown bodies. AC2 a reply shares the thread_key of its parent. AC3 a second run with no new mail writes nothing. AC4 the IMAP password is never logged or served. AC5 HTML-only mail contains no HTML or images after conversion |

## Decision: separate repo, option B (2026-12-05)

The bridge lives in its own sibling repo next to rela, not under `cmd/`. The
user chose option B ("prs to make the parts it needs from rela modular"): rela
moves only what the bridge needs out of `internal/` into `pkg/`, and the bridge
implements the sync surface against those packages. Option C (embedding a small
rela server in the bridge) was not chosen.
