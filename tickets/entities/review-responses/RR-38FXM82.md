---
id: RR-38FXM82
type: review-response
title: acl map --webhook passes a hook that is always refused
finding: The mapping check looked only at grants, not at the write mode of the hook's baseline.
severity: minor
resolution: 'The check fails and says why. Test: TestMapWebhook_ProposingHookFails.'
status: addressed
---
