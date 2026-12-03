---
id: RR-N5RCR71
type: review-response
title: 'Design: TestServerMainSubprocess calls main'
finding: 'The run-as refusal test sets os.Args and calls main, which the library has not.'
severity: significant
resolution: 'The test calls Main directly and checks exit code 1; new tests pin the usage exit codes.'
status: addressed
---
