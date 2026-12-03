---
id: RR-J46SRE2
type: review-response
title: 'Design: reset after fallback never fires'
finding: commitRound frames only on a moved hash, so a fallback followed by an equal replay leaves sent stale.
severity: significant
resolution: 'needReset flag on the sub: set on fallback, status change and re-PUT; commitRound marks changed while set; cleared when a reset frame is written.'
status: addressed
---
