---
id: RR-TBZ3ZSL
type: review-response
title: One failing journal entry stopped the sweep
finding: FollowJournaledMoves returned on the first error and the tick did nothing.
severity: minor
resolution: Other moves still follow; the sweep holds the old row of a failed move and logs it at Error. TestSweeper_Held.
status: addressed
---
