---
id: RR-3NHI1C0
type: review-response
title: Guard accepts commands that do not gate
finding: A command with || true or a trailing comment counted as coverage.
severity: minor
resolution: The parser refuses arguments it does not know and steps with continue-on-error.
status: addressed
---
