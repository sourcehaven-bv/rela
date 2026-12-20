# Retention across rela stores

Proposal for [#405](https://github.com/sourcehaven-bv/rela/issues/405).
This describes a rollout. It does not enable deletion or introduce configuration keys.

## Who decides

For each project the operator and data owner maintain a register of stored
data. They decide what to keep based on content, obligations, purpose and
service agreements. A developer supplies the inventory of copies and the
available deletion mechanisms. No duration follows from a type name or a
classification label alone.

Each row names the tenant, data category, store, owner, rationale and review
date. It specifies the event that starts the clock, the minimum and maximum
periods when applicable, the action at expiry and evidence of completion.
Record an explicit decision for indefinite storage. Flag missing decisions
and conflicting bounds for review. Never interpret a missing decision as
permission to delete.

## Map the copies before enabling enforcement

| Category | Clock to decide | Enforcement and verification |
| --- | --- | --- |
| Entities, faces, relations and attachments | End of purpose or closure | Use the manager's deletion and purge paths. Check ownership, remaining references and shared blobs before reclamation. |
| Versions, proposals and changesets | Supersession, completion or expiry | Apply history controls and proposal expiry independently. Include copied bodies, operation results and abandoned claims. |
| Records, flow runs and comments | Event, end of run or thread closure | Inventory existing schema and flow rules. Reconcile them with the register and report uncovered child rows. |
| Audit entries and associated values | Audit event | Prune through the audit mechanism. Verify chain continuity and removal of associated values. |
| Jobs, notifications, outboxes and logs | Completion or final failure | Include payloads, errors, retries and dead letters. Track external log sinks separately. |
| Temporary files, commands, caches and indexes | Creation or last valid use | Keep short cleanup timers. Sweep after crashes and test that rebuilding an index cannot restore expired rows. |
| Exports, backups, replicas and repository history | Copy creation and source expiry | Assign the external owner a disposal deadline. Replay outstanding deletions before a restore becomes readable. |

An operational timeout does not establish how long the business record
should survive. If a copy cannot meet the required deadline, report the gap
and change the storage design before accepting that data. For example, keep
a durable record of an outcome separately from a short-lived job payload.

## Rollout

1. Start with a read-only report per tenant. Collect effective settings from
   their existing sources, including fixed timers. Show the clock, bounds,
   next cutoff, owner, uncovered stores and last successful sweep. Include
   estimates and counts without exposing row contents. Restrict the report
   to operators.
2. Follow the audit and history plans from #552. Use the planned tenant
   scheduler and report for additional stores. Preserve the audit floor
   and the seven-day delay for shorter settings in the audit plan. Display
   pending settings separately and invalidate a pending cutoff on policy
   change. Do not silently override schema or flow settings.
3. Add one store at a time. Preview the affected counts, obtain owner sign-off
   and enable bounded, resumable batches. Recheck the effective policy, holds
   and eligibility immediately before deletion. If a hold cannot be checked,
   stop that batch and alert the operator. Persist progress after success.
   A retry must tolerate an already absent item.
4. Record the tenant, policy revision, cutoff, counts, failures and next
   attempt without copying deleted content into evidence. Report overdue
   work until all copies are accounted for. A successful primary-store sweep
   cannot certify disposal by an external system.

## Acceptance checks

Use a fixed clock and two tenants. Exercise the exact expiry boundary, a
shorter policy withdrawn during the delay, a longer policy applied during
a batch, a hold arriving after preview, interruption and restart, and a
restore containing expired data. Verify each supported backend and the
report after a partial failure. For proposal completion, preserve an
already applied result while bounding its expiry. For rejection, refuse an
invalid expiry before changing any operation. Exercise both zero dates and
dates beyond the maximum lifetime.
