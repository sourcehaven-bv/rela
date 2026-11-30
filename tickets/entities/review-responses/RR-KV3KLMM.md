---
id: RR-KV3KLMM
type: review-response
title: Row issues go stale after a local edit
finding: Removing or moving a row shifts indices, so a row issue from the last save would mark the wrong row.
severity: significant
resolution: The widget hides row issues once its draft differs from the saved value; useAutoSave replaces them on the next save of the property.
status: addressed
---
