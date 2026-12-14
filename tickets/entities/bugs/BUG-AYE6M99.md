---
id: BUG-AYE6M99
type: bug
title: CalDAV answers reveal whether a guessed hidden value is right
description: A CalDAV PUT was compared with the raw stored row, so whether it was refused showed if a guess of a hidden property was right. The same comparison refused ordinary edits by a caller who cannot see the status.
priority: low
effort: s
why1: withoutUnchanged compared the request with the raw stored row, so a correct guess of a hidden value left the write and a wrong one was refused.
why2: The function was written to keep unchanged values away from the field check. The natural source for "unchanged" was the row the write changes.
why3: A hidden value is served as empty or open. The client can then never send the stored value back unchanged, so the raw row was the wrong reference in both directions.
why4: The rule "a comparison that decides an answer uses the redacted row" existed for reads and for actions (when:), but not for a filter in front of a write check.
why5: Tests of a write refusal check one stored value at a time. A leak that shows only as a difference between two stored values passes such tests.
prevention: AM-caldav-hidden-value-not-guessable sends one request against rows that differ only in a hidden value and requires the same answer. The doc of withoutUnchanged states the rule.
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

## Description

A role can hide a property with `visible:`. A CalDAV collection can map that
same property to a to-do field. A caller who may update the row could then find
the hidden value by guessing (GitHub issue #352).

A CalDAV client sends the whole to-do on every update. `withoutUnchanged`
removes from the write whatever the client did not change, so that the field
check judges only real changes. It compared the request with the raw stored row,
also for hidden properties. A correct guess was therefore removed, and the write
was accepted with an ETag. A wrong guess stayed, and the write was refused
without an ETag.

The same comparison broke ordinary use. A client gets a hidden status as
`NEEDS-ACTION`. When the stored status was `done`, the client's unchanged to-do
looked like a change of the hidden property, and every edit was refused.

## Reproduction

1. Map `description: notes` in a CalDAV collection, and give a role `update` on
the type and a `visible:` block that does not name `notes`.
2. `PUT` the to-do with `DESCRIPTION:<guess>`.
3. The response has an ETag only when the guess equals the stored value.

## Threat model

- **Attacker:** a signed-in user who may read and update the row, but may not see
one of its mapped properties.
- **Asset:** the value of that property, and whether it has a value.
- **Entry point:** `PUT` on a CalDAV to-do. The attacker chooses every field, and
can repeat the request without limit.
- **Signals:** the status code, the ETag, the response body, and whether the
other fields of the same request were saved.
- **Rule:** the comparison that decides what counts as changed may use only the
request and the to-do as this caller can read it. Which fields the caller may
see or write is still decided by the role's grants, whose `when:` conditions are
judged on the stored row.
- **Must keep working:** a client that sends back the to-do it received, with or
without a change to a visible field.
- **Must not happen:** an unchanged to-do overwrites a hidden value or clears a
visible property that depends on it, such as the completion time.
- **Out of scope:** effects of a write that passed the field check, such as
validation and triggers. These judge the stored row on every write path.

## Severity

Low. The caller needs update access to the row, and a role must hide a property
that the collection maps. Releases v26.12.3 to v26.12.5 have the defect. After
an upgrade the operator has nothing else to do.

## Fix

Compare the request with the to-do this caller is served: the redacted row,
rendered by the same code as a `GET`. A field that equals the served one is not
a change. Everything else stays in the write, so the field check refuses a
hidden property whatever is stored.

Two served values need an extra rule:

- A completed to-do without a readable completion time is served with an invented
one that differs per request. Any completion time sent for it counts as
unchanged.
- Two priority numbers can map to one value. A priority counts as unchanged only
when the number is the served one.

A changed ETag on such a completed to-do is a separate defect, BUG-E2CITD.

Alternatives considered:

- Never remove a hidden property. This closes the leak, but clients always send
`STATUS`, so a caller who cannot see the status could no longer edit anything.
- Drop every hidden property without refusing, as `read_only:` does. This also
closes the leak, but a completed to-do would lose its completion time without
notice, and the attempt would leave no audit row.
