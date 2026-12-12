---
id: RR-OET6HX7
type: review-response
title: New GraphQueryer method raises plimsoll counts
finding: Adding MatchingFacesBatch to GraphQueryer adds an exported method to pgstore, sqlitestore, memstore, fsstore and storetest.Counting, which are pinned by plimsoll directives.
severity: minor
resolution: 'Plan: raise each directive by one; it is the documented required-interface exception for store implementations.'
status: addressed
---
