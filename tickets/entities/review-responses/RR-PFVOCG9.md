---
id: RR-PFVOCG9
type: review-response
title: migrate_face notes print uncovered values
finding: adoptionPlan.notes printed each stored value outside the mapping; reached from migrate_face and migrate adopt-face.
severity: critical
resolution: Notes now count the rows and name the property; values only with --show-values (also added to adopt-face). Test TestMigrateFace_NotesHideUncoveredValues.
status: addressed
---
