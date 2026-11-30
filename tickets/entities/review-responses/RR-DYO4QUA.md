---
id: RR-DYO4QUA
type: review-response
title: No concurrency guard on npm-publish
finding: A tag push and a dispatch for the same tag could both publish.
severity: minor
resolution: Added a job concurrency group per tag without cancel-in-progress.
status: addressed
---
