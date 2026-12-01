---
id: RR-PZOGENK
type: review-response
title: errHookInTx surfaced as a 422
finding: A hook asked to run inside a Tx returned a plain error that dataentry mapped to 422 validation_failed.
severity: minor
resolution: runSaveHook now wraps it through hookError, so it is logged and returned as ErrHookFailed (500).
status: addressed
---
