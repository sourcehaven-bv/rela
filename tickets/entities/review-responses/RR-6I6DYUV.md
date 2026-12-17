---
id: RR-6I6DYUV
type: review-response
title: HTML characters grow in storage
finding: The backends store < as six characters, so the size limits are reached early and a reviewer's edit can be refused.
severity: significant
resolution: The backends store the text as it was measured.
status: addressed
---
