---
id: RR-FZROYH1
type: review-response
title: Sort on a roll-up merges rows in id order
finding: withQueriedRollups returns entities without the computed roll-up value, so the merge sort sees every key as missing; ?sort=<rollup> was accepted because SharesProperty allowed roll-ups. samePropertyShape also ignored Rollup.
severity: critical
resolution: 'Roll-ups are refused on a list with several types: in columns, sort and filters at config load, and for sort and filter at request time (400). samePropertyShape also compares whether each definition is a roll-up. TestListSharesProperty_RefusesRollups and the config error table.'
status: addressed
---
