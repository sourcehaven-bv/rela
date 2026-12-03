---
id: RR-Y5EEZC2
type: review-response
title: Hub paths untested
finding: Re-PUT, mode change, A-B-A coalescing, refetch then reset and the drain race were untested.
severity: significant
resolution: Added TestLiveDelta_ReplaceKeepsOrResets, TestLiveDelta_CommitAndDrain and TestLiveDelta_DrainRace (race gate); replaced-sub checks reuse the existing current && s == ref.sub guard.
status: addressed
---
