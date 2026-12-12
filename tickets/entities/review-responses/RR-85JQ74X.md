---
id: RR-85JQ74X
type: review-response
title: Runtime fallback should only take untranspilable clauses
finding: matchFilters falls back on any CompileFilter error; after the load check only ErrNotTranspilable should reach the fallback.
severity: minor
resolution: 'Plan: fall back on errors.Is(err, ErrNotTranspilable) only; anything else returns the error.'
status: addressed
---
