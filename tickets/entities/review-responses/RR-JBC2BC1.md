---
id: RR-JBC2BC1
type: review-response
title: 'Search boxes do not say why a search is refused'
finding: 'A wildcard search is refused until enough letters are typed. The command palette, the pickers, the search page and the mention menu show a general message.'
severity: minor
resolution: 'The command palette, the pickers, the search page and the mention menu of the item editor show the reason that rela gives. Pinned by tests of refusedSearchReason and of each of these parts. The mention menu of the app editor still shows a general message; it asks for more letters before it searches.'
status: addressed
---
