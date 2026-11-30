---
id: RR-DW4VRLF
type: review-response
title: Arrow keys do not move after select-on-focus
finding: atStart/atEnd were false with all text selected.
severity: minor
resolution: atStart uses selectionStart, atEnd uses selectionEnd.
status: addressed
---
