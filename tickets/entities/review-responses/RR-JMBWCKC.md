---
id: RR-JMBWCKC
type: review-response
title: Channels are lost when a later op fails
finding: The channel guard detaches before the transaction, and only undoes its own delete.
severity: significant
resolution: 'Design: guards run last in the preparation. Every failure and every retry runs all undos.'
status: addressed
---
