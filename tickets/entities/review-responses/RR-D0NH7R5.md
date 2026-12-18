---
id: RR-D0NH7R5
type: review-response
title: Config data model has no merged-tree point in the load path
finding: Includes merge as Go structs (include.go mergeIncludes) and namespace qualification runs during include resolution, so no YAML tree of the merged schema exists between includes and namespace expansion.
severity: critical
resolution: 'Addressed in the design: the config data model is a virtual file set of path to bytes taken before include resolution, parsed on demand; package schemas join as virtual includes so the existing qualifier runs.'
status: addressed
---
