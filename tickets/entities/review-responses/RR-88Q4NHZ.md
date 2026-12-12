---
id: RR-88Q4NHZ
type: review-response
title: 'Design: comment suggestion accept rewrites the body unchecked'
finding: acceptOp only checks row update and patches through the ungated manager, so a role limited to some fields could rewrite the body by accepting its own suggestion.
severity: critical
resolution: acceptOp checks the body against the caller's field grants before resolving the comment (403 field-affordance:read-only:_content, audited, comment stays open); the patch goes through the field-gated manager as a backstop. Test TestCommentSuggestion_AcceptRespectsBodyField.
status: addressed
---
