---
id: RR-Y4JRXMT
type: review-response
title: Whitespace in a markdown entry never matches
finding: An entry such as body.text with a trailing space passes validation but never matches the trimmed runtime ref, so the value is silently flattened.
severity: minor
resolution: 'Addressed: validateWebhookMarkdown rejects entries with surrounding whitespace; test added.'
status: addressed
---
