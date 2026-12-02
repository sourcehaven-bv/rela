---
id: RR-YQRC40D
type: review-response
title: 'Code: snapshot test cost and tag dependence'
finding: go list -export compiles deps; GOFLAGS tags could change the snapshot.
severity: significant
resolution: t.Parallel and GOFLAGS cleared; no short skip since CI runs no -short and the gate must run.
status: addressed
---
