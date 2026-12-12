---
id: RR-JN0G2E0
type: review-response
title: commentbody absent() hides a deleted main baseline
finding: Skipping every missing baseline lets the -against gate pass when the main one is deleted.
severity: significant
resolution: Dropped the frontend baseline path and absent(); the scan no longer skips frontend.
status: addressed
---
