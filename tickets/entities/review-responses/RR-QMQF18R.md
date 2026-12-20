---
id: RR-QMQF18R
type: review-response
title: Manual-ID refusals answered 500
finding: entity.ValidateID and generateID refusals are untyped, so a bad or missing manual id on create and on the dry run became a 500 with an ERROR log per keystroke.
severity: significant
resolution: Typed at the source and classified as invalid by ClassifyCreateError; handler tests drive a bad id, a missing id and the dry run.
status: addressed
---
