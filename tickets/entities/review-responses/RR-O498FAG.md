---
id: RR-O498FAG
type: review-response
title: The schema is read twice per submit
finding: stubs.go:194 reads the schema again to find the plural that the page build already had. Carry it in the built page.
severity: minor
status: open
---
