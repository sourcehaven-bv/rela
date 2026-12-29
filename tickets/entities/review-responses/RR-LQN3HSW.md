---
id: RR-LQN3HSW
type: review-response
title: Preflight queue eligibility and report skipped rows
finding: Ineligible users or full queues could incur provider costs and the success message omitted skipped rows
severity: significant
resolution: Open the buffered session before calling the model. Report skipped row count. Test refusal before provider use.
status: addressed
---
