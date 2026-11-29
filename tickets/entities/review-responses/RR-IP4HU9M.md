---
id: RR-IP4HU9M
type: review-response
title: Export renders rows as Go maps
finding: FormatValue printed map[...] for rows, and its comment said no type stores an object.
severity: minor
resolution: 'formatObject renders ''field: value'' pairs; rows are joined with ''; ''. Test pins the output.'
status: addressed
---
