---
id: RR-66UB7C7
type: review-response
title: joining counted ordinary edits as joins
finding: joining was !hasExisting (no alias), so the first edit of a rela-made to-do and every edit under a second href counted as a join; a 403 there would answer an edit that was saved.
severity: significant
resolution: 'collectionJoin decides from the stored membership: any edge between the to-do and the collection, at any face, as the listing counts it. A PUT of a member writes no membership. Revised after code review.'
status: addressed
---
