---
id: RR-OOVYJQ6
type: review-response
title: map[any]any rows are refused
finding: A row decoded as map[any]any was treated as not an object.
severity: minor
resolution: rowObject converts string-keyed map[any]any rows; non-string keys are refused with a clear message. Tests for both.
status: addressed
---
