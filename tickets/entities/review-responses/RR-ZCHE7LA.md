---
id: RR-ZCHE7LA
type: review-response
title: Contract test reads the UI-only /_config route
finding: The frontend contract test ran against the headless rela-server-memory, which answers 404 on /_config.
severity: critical
resolution: Contract test builds and runs rela-deck-memory in CI, just contract-fake and globalSetup.ts.
status: addressed
---
