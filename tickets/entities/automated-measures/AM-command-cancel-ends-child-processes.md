---
id: AM-command-cancel-ends-child-processes
type: automated-measure
title: 'Test: a cancelled command run ends while a child holds its pipes'
description: 'Proposed for BUG-80FBV00: cancel a run of a script with a long sleep and check that the run ends within the grace time.'
kind: test
location: internal/httpapi/command_output_test.go
status: proposed
---
