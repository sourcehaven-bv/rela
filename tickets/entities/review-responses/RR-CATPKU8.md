---
id: RR-CATPKU8
type: review-response
title: Diff must keep the key cell out of values
finding: Server rejects values that name the key cell. The diff must exclude key from update and insert values and send it as the op's key.
severity: significant
resolution: diffRows compares and emits only non-key cells; key goes on the op. Unit test asserts no op's values names key.
status: addressed
---
