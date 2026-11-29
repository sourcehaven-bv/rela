---
id: TKT-7JP7SGJ
type: ticket
title: 'Rows: fold row text into the owner search text'
kind: enhancement
priority: medium
effort: m
status: backlog
---

## Description

Index the string cells of a rows property in the owner's search text so a search
for an ingredient finds the recipe. Needs IndexText\, MatchTextFields\, the
bleve mapping and a search_text backfill on postgres and sqlite together. The
visible: field scope must gate the folded text by the rows property.

Follow-up to TKT-0VGEGH3 (FEAT-PULEF9Y, research RES-M4RSM7A).
