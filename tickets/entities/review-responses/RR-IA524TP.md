---
id: RR-IA524TP
type: review-response
title: inverseOf duplicates InverseOwner
finding: check.go reimplemented the inverse lookup.
severity: nit
resolution: check.go uses metamodel.InverseOwner. The toggle code keeps its scan because hand-built metamodels lack the index.
status: addressed
---
