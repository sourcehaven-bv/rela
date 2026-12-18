---
id: RR-044ASLY
type: review-response
title: FromYAML would break loading of valid projects
finding: configedit FromYAML refuses anchors, aliases and merge keys that yaml.Unmarshal in the loaders accepts, and re-serialising drops comments and line positions.
severity: critical
resolution: 'Addressed in the design: files without a delta are served as their original bytes; a file is parsed only when a step or tool needs its tree. A golden identity test covers anchors and merge keys.'
status: addressed
---
