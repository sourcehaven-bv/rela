---
id: RR-PR291KD
type: review-response
title: Nested Lua bindings could be missed
finding: A test over the top-level rela table misses piles, oauth and other nested tables.
severity: significant
resolution: TestEveryBindingIsClassified walks every table of a runtime with all dependencies wired.
status: addressed
---
