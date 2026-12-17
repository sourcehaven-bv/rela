---
id: RR-JSP7S05
type: review-response
title: Create link and card guard need the walk form
finding: pageTabLinks must use the first step's resolved direction; cardReach refuses a scope with no relation.
severity: minor
resolution: walkLinks uses the first step's resolved direction and only links when the walk may end after it; cardReach accepts IsRelation(). Tested.
status: addressed
---
