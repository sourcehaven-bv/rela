---
id: RR-Q07ZDRD
type: review-response
title: Empty cells must not be sent as null
finding: A cleared cell widget emits undefined or empty string; sending it as a key would trip required/type checks inconsistently.
severity: minor
resolution: The widget deletes a cell key when its value is undefined, null or empty string.
status: addressed
---
