---
id: RR-0BT1JD3
type: review-response
title: The log test replaces the default logger directly
finding: golangci-lint forbids slog.SetDefault in tests.
severity: significant
resolution: The test uses logtest.Capture.
status: addressed
---
