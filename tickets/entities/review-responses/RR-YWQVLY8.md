---
id: RR-YWQVLY8
type: review-response
title: Config loading gaps
finding: retention.yaml missing from configRootFiles; no runtime-break behavior; job existence decided at boot contradicts hot reload.
severity: minor
resolution: Loaded via config.Loader and configRootFiles; last good config kept; jobs always registered and read config per run.
status: addressed
---
