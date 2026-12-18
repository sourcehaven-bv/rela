---
id: RR-31WRPWW
type: review-response
title: Duplicate store config in two test helpers
finding: TestConformance_CaseInsensitiveDisk and openCaseStore build the same config.
severity: nit
reason: The conformance helper also wires observers; folding both into one helper adds a parameter for one caller.
status: wont-fix
---
