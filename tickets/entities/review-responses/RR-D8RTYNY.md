---
id: RR-D8RTYNY
type: review-response
title: One unsupported target type fails the whole condition without guidance
finding: foldHop returns ErrTraversalUnsupported for a type the reader cannot fold; for an expanded traversal the error did not say which relation or how to avoid it.
severity: significant
resolution: relresolve wraps a failing expanded part with the relation and type and advises type= (errors.Is still holds). Documented in GUIDE-schema. TestAnswer_UntypedUnionPartErrorNamesTheType.
status: addressed
---
