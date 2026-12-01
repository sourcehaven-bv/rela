---
id: RR-37DDY4Y
type: review-response
title: Leaving a conflicted cell saves over the other value
finding: '[security] After a conflict the typed value stays; blur or an arrow key committed it with the new revision, over the other value and without confirmation. Conflicts with the threat model and the guide. Raised in PR review.'
severity: significant
resolution: 'saveCell skips a cell in conflict unless the commit is an explicit Enter. Test: conflict, ArrowDown to a neighbour row and blur make no second update; fails without the fix. Guide and threat model state it.'
status: addressed
---
