---
id: RR-HFT51T5
type: review-response
title: Read gate found by type assertion
finding: Check found the read gate by asserting on FieldGate, with a fallback that hid everything.
severity: significant
resolution: HiddenFields is a required method of FieldWriteGate; the assertion and fallback are gone.
status: addressed
---
