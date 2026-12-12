---
id: RR-IK7VNFH
type: review-response
title: Tests miss the warnings-before-notice order
finding: No test combines warnings and a notice; id parsing by field index was brittle.
severity: minor
resolution: TestTypeNotice_AfterWarnings; createdID parses the Created line.
status: addressed
---
