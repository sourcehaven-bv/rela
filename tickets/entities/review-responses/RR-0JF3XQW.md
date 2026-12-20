---
id: RR-0JF3XQW
type: review-response
title: Old index is dropped when its replacement create fails
finding: A failed create is reported unenforced and the orphan is still dropped, so the doc comment overstated the guarantee.
severity: minor
resolution: Doc comment now states the behaviour; keeping the orphan on a failed create is part of follow-up TKT for rolling deploys.
status: addressed
---
