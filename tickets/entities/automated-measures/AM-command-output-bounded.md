---
id: AM-command-output-bounded
type: automated-measure
title: 'Test: the output that a command run keeps is bounded'
description: Runs commands with 3 MB of output to check the limits on stderr and line length, and checks the limits on error text, files and labels directly (BUG-O5K3SV0).
kind: test
location: internal/httpapi/command_output_test.go
status: active
---
