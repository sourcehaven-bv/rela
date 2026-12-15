---
id: RR-2YWJ73O
type: review-response
title: 'The length of a search text does not bound its cost'
finding: 'The index search does work for each word, also a repeated one, so the limit on the characters of q is not enough.'
severity: significant
resolution: 'search.Terms drops repeats and refuses more than 50 different words, for every route and caller. The index search also limits wildcards. Pinned by TestTerms, TestIndex_SearchLimits, TestIndex_RepeatedTerm and TestListReads_RefuseAnUnusableQuery. Also in released routes: BUG-TYHEMHJ.'
status: addressed
---
