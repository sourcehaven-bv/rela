---
id: RR-X3N4CCP
type: review-response
title: 'Design: class could be written through configedit'
finding: configedit allows lists.*.group_by.** so a client could write a class key into YAML.
severity: minor
resolution: Class is yaml:"-" so it is never read from YAML; TestListGroup_ClassNotReadFromYAML pins it.
status: addressed
---
