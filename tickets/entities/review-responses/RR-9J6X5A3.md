---
id: RR-9J6X5A3
type: review-response
title: npm-pack install surface larger than needed
finding: Root npm ci installs all SPA dependencies; tests are not run before pack.
severity: minor
resolution: npm-pack runs typecheck and unit tests before pack. It keeps the root npm ci because the package builds with the hoisted root typescript and vitest; scripts are ignored and the job has no publish credential.
status: addressed
---
