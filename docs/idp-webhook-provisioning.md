# Provisioning users from an identity proxy (webhooks)

rela can auto-provision a `person` entity for each user of an upstream identity
proxy, driven by the proxy's webhooks. This is the companion to the signed-JWT
*identity* feature (see [server-security.md](server-security.md)): identity says
*who is making this request*; provisioning says *keep a local record of every
user, so ACLs and relations can point at it*.

The flow is **thin-notify + fetch-details**, and it is **provider-agnostic**:

1. The proxy sends rela a small **signed-JWT webhook** — "a membership changed
   for user X in org Y" — to `POST /webhooks/idp`.
2. rela **verifies** the webhook's signature (same JWKS/issuer as identity, its
   own audience) in Go, then dispatches a named **Lua action** with the claims.
3. The action **fetches** the user's authoritative data from the proxy's API and
   **upserts** a `person` entity keyed on the stable subject (`sub`).

Everything proxy-specific — which API to call, how to authenticate to it, which
JSON fields to read — lives in the **Lua action and the secrets**, not in rela's
Go. rela ships only generic building blocks (`crypto.*`, `http.*`); pointing at a
different proxy is a script + config change, no rebuild.

> User-provisioning is one *use* of two general features: the signed-webhook
> receiver (`POST /webhooks/idp` verifies a signed-JWT body and dispatches a named
> Lua action) and the `crypto.*` primitives (so an action can sign an
> authenticated outbound request). Any webhook-driven action — not just
> provisioning — is built the same way.

The reference action below targets [Pratique](https://github.com/sourcehaven-bv/pratique),
whose operator API is HMAC-signed. A different proxy would use a different action.

## 1. Add a `person` type to your schema

The action upserts a `person`, so the type must exist. Minimal shape:

```yaml
# schema.yaml
entities:
  person:
    label: Person
    id_prefix: "PSN-"
    properties:
      sub:
        type: string
        required: true   # the stable IdP subject — the match key
      email:
        type: string
```

Key on `sub`, not email: the subject is stable across email changes, so
attribution and any ACLs targeting the person survive a rename.

## 2. Add the `idp-sync` action

Copy [`examples/idp-sync.lua`](../examples/idp-sync.lua) into your project's
`actions/` directory, and register it:

```yaml
# app.yaml
actions:
  idp-sync:
    label: "Sync a user from the IdP"
    script: idp-sync.lua
    capabilities:
      http: true
      secrets: [idp_operator_url, idp_operator_key, idp_org_id]
```

The `capabilities:` block is **required**. Scripts reach no ambient capability
unless they declare it: without `http: true` the script fails with `attempt to
index a nil value (global 'http')`, and without the `secrets:` names
`rela.secrets.idp_operator_url` is `nil`.

Note that `secrets:` names individual keys rather than being a boolean. This
action needs the IdP credential and nothing else, so it does not receive the
rest of `.rela/secrets.yaml` — your database DSN and unrelated API keys stay out
of a script that makes outbound HTTP calls.

The action reads `rela.params.user_id` / `.org_id` (set by the webhook receiver
from the verified claims) and `rela.secrets` (below). It signs a Pratique
operator-API request using the generic `crypto.*` primitives — the
Pratique-specific canonical string and `X-Pratique-*` header names live entirely
in this script.

The action runs as `system:idp-webhook:<event>`, for example
`system:idp-webhook:membership.created`. Its writes are limited by that name's
grants in `acl.yaml`. Each event is its own name, so grant each event you
handle, or give the grant to the `everyone` role:

```yaml
# acl.yaml
assignments:
  "system:idp-webhook:membership.created": idp-sync
  "system:idp-webhook:membership.updated": idp-sync
  "system:idp-webhook:membership.deleted": idp-sync
```

The name is reserved, like every `system:` name, so no request can claim it.
For the same reason the action cannot author a comment or own a pile, which
only people can. Older releases ran the action as `webhook:<event>`. An
`acl.yaml` assignment of that name is moved to the new name when the policy
loads, with a warning to rename it, and a request that claims `webhook:<event>`
is refused.

## 3. Configure the operator credential

The action fetches the org's member list (`GET /api/v1/orgs/{id}/members`) over
Pratique's HMAC-signed operator API and picks the user out of it. Pratique has
no GET for a single member. Each webhook therefore downloads the whole list;
for a very large org a single-member route on the IdP would be cheaper. The
action needs the base URL, the shared HMAC key and the IdP org this deployment
serves:

```yaml
# .rela/secrets.yaml   (gitignored)
idp_operator_url: https://id.example.com
idp_operator_key: <the operator HMAC secret>
idp_org_id: <the Pratique org id of this deployment>
```

Pratique sends every org's membership events to every webhook endpoint, and
rela stores roles per subject, not per org. The action therefore acknowledges
and ignores an event for any org other than `idp_org_id`. Without that check, a
user deactivated in your org but active in another would get the other org's
roles back from its next event.

The key never touches Lua as crypto material — the script passes it to
`crypto.hmac_sha256_base64`, which signs in Go. Treat it like any other secret.

## 4. Enable the webhook receiver

Start rela with the webhook flags. They **require** the identity JWT flags
(`-jwt-issuer` / `-jwt-jwks-url`) — the webhook reuses that JWKS as its trust
root, and pins its **own** audience so an identity assertion can't be replayed as
a webhook (and vice versa):

```text
rela-server \
  -jwt-issuer   https://id.example.com \
  -jwt-audience app://your-rela \
  -jwt-jwks-url https://id.example.com/.well-known/pratique/jwks.json \
  -webhook-audience app://your-rela-webhook \
  -webhook-action  idp-sync
```

(Env fallbacks: `RELA_WEBHOOK_AUDIENCE`, `RELA_WEBHOOK_ACTION`.) With both
webhook flags set, `POST /webhooks/idp` is mounted; leave them unset and the
endpoint does not exist.

### Why the endpoint is safe without a same-origin check

`/webhooks/idp` authenticates itself by **verifying a signed JWT body** — not a
proxy-set header, not a session cookie. A browser cannot forge an ES256
signature, so the endpoint is CSRF-immune by construction. It therefore lives
outside `/api/` and needs neither the same-origin gate nor the CSRF-exempt
heuristic the calendar feeds and CalDAV rely on. A forged or unsigned body is
rejected with 401 before any action runs.

## 5. Point the proxy's webhook at rela

Configure Pratique to send membership and organization webhooks to `https://your-rela/webhooks/idp`
with a JWT body whose:

- `iss` matches `-jwt-issuer`,
- `aud` matches `-webhook-audience`,
- claims include `event`, plus the `user_id` and `org_id` the table below
  requires for that event,
- and a `jti` (used for redelivery dedup — a retried webhook with the same `jti`
  is acknowledged without re-running the action).

The `event` claim decides which other claims are required and where the event
goes:

| Event | Required claims | Goes to |
|---|---|---|
| `membership.*` | `user_id`, `org_id` | the action |
| `organization.*` | `org_id` | the organization handler |
| any other event | `user_id` | the action |

The action receives every event outside `organization.*`, including event types
rela does not know. The action decides which ones to act on.

Organization events are acknowledged and logged. In tenant mode with
`-tenant-provision=webhook` or `lazy`, an `organization.created` for an org
that has no tenant creates its tenant first: 200 when it is ready, 202 when it
is still running after 10 seconds, 502 on a failure so the IdP retries, 503
over the rate cap, and 503 with `Retry-After` when the create needs an
operator, so the IdP keeps the event until the operator has acted. An `organization.created` for an erased org does not
recreate it: it is acknowledged and logged at warning level, and only
`rela-server tenant create -recreate` brings the org back. With the default
`-tenant-provision=off` the event is acknowledged and dropped. See "Provisioning tenants automatically" in
[postgres-backend.md](postgres-backend.md). The IdP does not redeliver an
acknowledged event, so an event received before provisioning was on is not
replayed. In tenant mode the IdP webhook needs `-tenant-idp-org-api`. An
`organization.deleted` suspends the org's tenant and is logged at warning
level; erase that tenant by hand. An `organization.updated` makes the server
read the org's status from the IdP and suspend or resume its tenant to match;
an org the IdP no longer knows is suspended. See "Suspension follows the IdP"
in [postgres-backend.md](postgres-backend.md) for the responses.

A `membership.*` event without `org_id` used to reach the action. It is now
rejected with 400. The reference action already failed without `org_id`.

## What you get

On each membership change, the `person` materializes (or updates) with its `sub`
and `email`. The action is idempotent, so redeliveries and repeated changes never
duplicate. Those `person` entities are then ready for ACLs and relations —
e.g. an incoming ACL feature can match the request principal's `sub` against the
`person.sub` property so policy targets the readable entity, not a raw id.

## Storing roles for background jobs

The action may also return `asserted_roles`, a list of the IdP role names of the
user. rela stores them for the webhook's verified subject, so a scheduled
`for_each` task that runs as the person holds the rela roles
`asserted_role_assignments` maps them to. The reference action returns the
member's roles only when its `status` is `active`. Pratique deactivates a member
by setting the status to `inactive` and keeps its roles. So for any other
status, a missing status, or a user who is not in the member list, the action
returns an empty list, which clears the stored roles. It does not change an
existing `person`, so a grant that reaches the user through that entity's
relations is not revoked by clearing the roles.

A failed operator call keeps the stored roles and lets Pratique retry. For a
`membership.deleted` event the action clears the roles even when the call
fails, because the event itself proves the membership is gone. A deactivation
(`membership.updated`) still needs the call to succeed; if Pratique gives up
retrying, its dead-letter log is the signal that a revocation did not land.
See "Stored asserted roles" in [acl-security.md](acl-security.md) for the trust
model and the revocation caveat.

## Behavior reference

| Situation | Result |
|---|---|
| Valid webhook, user is an active member | `person` upserted, roles stored; 200 |
| Valid webhook, user not active (`inactive`, `pending`, no status) | acknowledged, no `person` created or changed, roles cleared; 200 |
| Valid webhook, user not in the member list (also an unknown org) | acknowledged, no `person` created or changed, roles cleared; 200 |
| Valid webhook for an org other than `idp_org_id` | acknowledged, nothing changed; 200 |
| Operator API answers non-200 (404 included) or bad JSON | 502 so Pratique retries, stored roles unchanged; for `membership.deleted`, roles cleared; 200 |
| Bad / unsigned / wrong-audience body | 401, action not run |
| Missing a claim the event requires (see the table in section 5) | 400, nothing runs |
| Valid `organization.*` event | acknowledged and logged, action not run; 200 (tenant mode: see "Suspension follows the IdP" in [postgres-backend.md](postgres-backend.md)) |
| Redelivered webhook (same `jti`) | deduped, action not re-run; 200 |
| Action fails, or returns `message_type = "error"` (IdP fetch error, etc.) | 502, stored roles unchanged, `jti` forgotten so a retry runs again |
| Action returns `asserted_roles` | roles stored for the verified subject; 200 |
| Storing the roles fails | 502, `jti` forgotten so a retry runs again |
