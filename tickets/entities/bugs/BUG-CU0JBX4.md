---
id: BUG-CU0JBX4
type: bug
title: 'Copy guard skips a rule whose when: fails'
description: 'An evaluation error in a guard rule selector lets the copy through; script errors are not logged in full; relations: and related() are refused on faces without need.'
priority: medium
effort: s
why1: checkEntityAgainstRule returned an empty result for a selector error, the same result as a rule that does not apply.
why2: 'Validation was advisory when that code was written: a skipped rule cost a missing finding and nothing else.'
why3: TKT-45B6U09 made a publication depend on the result and reused the engine. Its review covered script errors, load errors and unread rows, not errors inside a selector.
why4: The engine had no separate outcome for "unknown whether the rule applies", so the gap was not visible in its result type.
why5: A change that makes an existing check decide a write does not list the ways the check can end without a verdict, so each one stays open until a review finds it.
prevention: A selector error is now a reported failure. AM-validation-selector-error-reported pins it in the engine and through a guarded copy.
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

## Description

A copy can name validation rules under `guard.validations`. A rule that cannot
be judged must refuse the copy. Three gaps were reported on the first version
(GitHub issues #409, #369 and #370), and one restriction became obsolete.

1. An evaluation error in a rule's `when:` or `when_condition:` is read as "the
rule does not apply", so the copy goes ahead. The value that causes the error
can be in the draft itself: `regex('abc', entity.pattern)` fails when the draft
holds the pattern `(`.
2. The server log has only the number of script errors, not the script, line and
message. The guide says the details are in the log.
3. The guide does not say that a hidden property of a related entity looks empty
to a rule.
4. A guard rule on a face may not use `relations:` or `related(...)`, because
both counted the edges of every face. BUG-8KDJRFP and TKT-GXMOGAZ fixed that.

The reviews of the fix found more ways past a guard:

5. A copy accepts a source that is not of its `from:` type. Guard rules are
about another type then, so none applies.
6. A stored value that is not of the declared type reads as empty, so
`amount>1000` does not apply to "5.000".
7. An empty value stops a `when_condition` such as `entity.count > 5 or
entity.status == 'done'`, also when the other side is true.
8. A filter reads a list of numbers, booleans or dates as an empty list
(BUG-12LVK86).
9. An edge whose target cannot be judged counts toward `min` when `max` is set.

## Expected

- A selector that fails reports the rule as not run on that entity, and the copy
is refused with `rule_unchecked`. `rela validate` and `rela analyze validations`
report it too. An absent value still means the rule does not apply.
- Each script error is logged with its path, line and message. The caller gets
none of it.
- A guard may use `relations:` and `related(...)`. The general startup check of
all rules (`validator.CheckRules`) refuses a rule that cannot work.
- A copy refuses a source of another type as missing.
- For a guard, a rule that did not really judge the source counts as not run.
The schema fails to load when a guard names a rule that cannot do so.
- The guides describe this.

## Security

The author of a draft may control the values a rule reads. An error must
therefore never switch a guard off. The refusal names the rule only; the log
line holds the entity id and the script's own message, and goes to operators.

### Impact on released versions

The source type check in #413 applies to every copy definition, including copies
without validation rules. Earlier builds could apply a definition to a source
outside its declared type. The permissions and field selection for the declared
type then offered no assurance about the actual source. Where a copy reads with
elevated rights, data could reach a destination whose readers could not read it
at the source. A published or otherwise protected destination could also contain
content that had never passed the intended checks. The impact depends on the
configured copies, their grants and the visibility of the destination.

The check is absent in v26.12.5. The first published release containing the fix
is v26.12.6. Upgrade older installations and review past copies, including those
made without validation guards. Compare the source type at the time of each copy
with the definition then in force. Where they differ, review the destination,
its readers and downstream exports. Upgrading prevents new mismatches. It leaves
existing copies intact. Missing history can limit that review.
