---
id: RR-E2XYU4P
type: review-response
title: Mail retry claim is wrong
finding: The page said a failed send retries the job. The outbox retries delivery and a mail.send error means refused.
severity: significant
resolution: 'Rewrote the sentence: the outbox retries delivery and a mail.send error marks the job failed.'
status: addressed
---

The page said a failed send retries the job. The outbox retries delivery and a
mail.send error means refused.
