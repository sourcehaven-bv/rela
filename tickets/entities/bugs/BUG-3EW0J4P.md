---
id: BUG-3EW0J4P
type: bug
title: analyze all reports a clean run when rows could not be checked
description: The JSON of rela analyze all hides unread rows and relation property errors, exits 0 on errors, and crashes on an unreadable file.
priority: medium
effort: s
why1: AnalyzeAll copies rule failures into Summary field by field and skipped Unread; writeAnalyzeAllJSON builds its status from those fields and returns no exit error.
why2: Unread rows were added to RuleFailures later (TKT-C9CCC13) and wired into the validation writers only. Nothing ties Summary to RuleFailures.HasErrors.
why3: The JSON form of analyze all returns before the text sections that set the exit code, so each new kind of failure must be added in two places.
why4: No test ran analyze all in both formats on the same data and compared the results.
why5: The JSON and text forms of one command derive their verdict separately, so agreement depended on reviewers noticing each new failure kind.
prevention: TestAnalyzeAll_FormatsAgree runs both formats on each failure kind and compares exit code, status and summary. Summary.NotValidated is the single count of what the rules did not judge.
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

## Description

`rela analyze all -o json` (GitHub issue 398) gives a different verdict than the
text output:

1. A validation rule skips a row it cannot read, such as an encrypted file. `analysis.Summary` did not count these rows, so the status was `success` with the message "All analyses passed". The text output listed the rows and exited with 1.
2. The JSON form exited with 0 when a rule failed or could not run. `GUIDE-testing` says it exits with 1, as `analyze validations` does.
3. Invalid relation properties were listed in the text section, but the summary counted entity properties only.
4. A file that cannot be parsed made the command panic. `AnalyzeAll` returned no summary for an incomplete content-state scan, although its contract promises one.

5. With `--prose`, an unreadable file stopped the command without a report, and a failed rule hid the prose findings in the text output.

## Expected

The exit code, the JSON status and the text summary give the same verdict. One
exception is documented in `GUIDE-testing`: property errors give status `error`
with exit code 0.

A run is never a pass when a rule could not read a row it applies to, or when a
file could not be parsed. An encrypted row that no rule covers is not counted. A
relation type with a cardinality bound still stops the whole command when its
data cannot be read (TKT-RNBLAC).
