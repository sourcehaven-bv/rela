---
id: RR-ARW18JI
type: review-response
title: Doc comment, instructions and error naming nits
finding: EntityDef doc overstated the YAML mirror; NOTICE instruction sent to every session; validateNotice lost the source file.
severity: nit
resolution: Reworded the EntityDef doc; the instruction is added only when a type has a notice; errors use describe(name).
status: addressed
---
