---
id: RR-L3NOB5J
type: review-response
title: Per-read pipeline decorator re-runs and tears
finding: config.Loader has many users and app.yaml hot-reloads alone, so running the pipeline per Load repeats work and mixes outputs from different inputs.
severity: significant
resolution: 'Addressed in the design: one pipeline result per generation; an app.yaml hot reload reruns the pipeline and publishes only if non-app outputs are byte-equal.'
status: addressed
---
