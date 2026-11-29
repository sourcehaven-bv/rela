---
id: RR-13ZABMT
type: review-response
title: hidden_on_phone on a placed row was rejected with wrong advice
finding: Rejecting builtins hidden_on_phone for a placed row told the operator to set permission, which does not address phone width.
severity: minor
resolution: Kept the rejection (the pinned row is never drawn, so the entry has no effect) and rewrote the message to say so.
status: addressed
---
