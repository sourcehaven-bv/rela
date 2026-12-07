---
id: TKT-NAJIA4R
type: ticket
title: Vendor mermaid 12.3.0 for the site
kind: chore
priority: medium
effort: xs
started: "2026-12-07"
completed: "2026-12-07"
status: done
---

## Description

#269 bumped the frontend's mermaid to 12.3.0 but left `site/theme/assets/js/mermaid.min.js` at 11.16.1, so `site/check-vendored.sh` fails the Pages build. Copy the locked bundle and update `VENDORED`.
