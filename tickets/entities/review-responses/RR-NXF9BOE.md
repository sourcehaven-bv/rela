---
id: RR-NXF9BOE
type: review-response
title: not related() ignores face-tailed edges left by a scope change
finding: '[security] Edges filed on a face before a relation changed from content to identity keep their tail and are invisible to related(); a not related() grant then passes on every face.'
severity: minor
resolution: Upgrade note in GUIDE-acl-security.md names the face-tailed edges and how to fix them; the security code review agreed docs suffice.
status: addressed
---
