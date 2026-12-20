---
id: RR-JTCOJ32
type: review-response
title: Type aliases pass the gate as unknown
finding: type:<alias> would be judged as an unknown type.
severity: minor
resolution: searchGateTypes resolves aliases with meta.ResolveAlias; TestGateSearchQuery alias case.
status: addressed
---
