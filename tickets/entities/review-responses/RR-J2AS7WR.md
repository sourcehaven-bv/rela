---
id: RR-J2AS7WR
type: review-response
title: Validator hashed a hidden body
finding: canonical.EntityETag hashed the raw body even when the body is hidden, so the validator could test guesses of it.
severity: critical
resolution: entityView blanks the body when hidden or redacted names it; tests show a hidden body keeps the validator and a visible body keeps the served ETag; canonical.BodyField pinned to acl.ContentField.
status: addressed
---
