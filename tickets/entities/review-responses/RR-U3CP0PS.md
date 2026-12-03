---
id: RR-U3CP0PS
type: review-response
title: 'Design: PR 2 breaks rela-server mid-stack'
finding: rela-server keeps using httpapi UIHost while dataentry moves to uihost.
severity: significant
resolution: httpapi keeps UIHost, UI and APIRoute as aliases of the uihost types until PR 3; docscapture waits for phase 6.
status: addressed
---
