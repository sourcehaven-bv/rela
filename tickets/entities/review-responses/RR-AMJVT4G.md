---
id: RR-AMJVT4G
type: review-response
title: Hook sees unredacted values and can echo them
finding: '[security] old_entity and entity are raw; a refusal message may quote a value hidden from the caller.'
severity: minor
reason: Operator disclosure decision, documented in GUIDE-flows Security notes; a hook must see all values to normalise them.
status: wont-fix
---
