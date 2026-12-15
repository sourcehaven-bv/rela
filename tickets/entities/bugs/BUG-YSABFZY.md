---
id: BUG-YSABFZY
type: bug
title: 'The index search can leave out readable rows'
description: 'The search index of a project in files stopped after 10,000 hits, before the access check. With many matching rows the reader may not see, the rows the reader may see could be missing from the result.'
priority: medium
effort: s
why1: 'The index search asked bleve for at most 10,000 hits.'
why2: 'The access check ran on those hits only, so a hidden row could take the place of a readable one.'
why3: 'The cap was set as a practical upper bound, before searches checked access per row.'
why4: 'Test projects held far fewer matching rows than the cap, so no test reached it.'
why5: 'No rule said that a limit may apply only after the access check.'
prevention: 'The index search returns every hit, and the access check runs on all of them. TestIndex_SearchAdmitsEveryHit pins it with more hidden rows than the old cap.'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

## Description

The index search returned at most 10,000 hits and then checked access on them.
When more rows matched, readable rows could be left out.

## Fix

The index search now returns every hit, and the access check runs on all of
them. Fixed in TKT-6N63RJ1.

Found in the review of TKT-6N63RJ1.
