---
id: TKT-FTIVCM6
type: ticket
title: Detect attachment rows that name a missing object
kind: enhancement
priority: low
effort: m
status: backlog
---

## Description

An attachment row can name an object that is missing from the bucket, for
example after a manual delete or a bucket lifecycle rule. The read then fails.
Add a verify step to `rela db blobs` that lists rows whose object is missing,
and re-uploads under a new key when another row or the database still holds the
bytes.
