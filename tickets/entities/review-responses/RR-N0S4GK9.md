---
id: RR-N0S4GK9
type: review-response
title: Refusal test does not check the message; no missing-token case
finding: Tests only checked that no PATCH was sent.
severity: minor
resolution: The refusal test asserts the conflict toast; a new test checks that a read without a token sends no precondition.
status: addressed
---
