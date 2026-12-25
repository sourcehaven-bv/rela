---
id: RR-EBUIKDK
type: review-response
title: A copy does not check enforced rules after numbering
finding: 'A copy checks enforce: write rules while planning, before the number exists, and not again. A rule that reads the number was judged on the wrong state.'
severity: minor
resolution: A copy that gets a number is judged inside the transaction, after the number is set. Pinned by TestSequence_CopyIsJudgedWithItsNumber.
status: addressed
---
