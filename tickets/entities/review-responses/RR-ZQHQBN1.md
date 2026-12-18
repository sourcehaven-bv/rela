---
id: RR-ZQHQBN1
type: review-response
title: Server start and cleanup repeated
finding: privacyServer and uiServer repeated the newServer and cleanup block, and the helpers lived in a Configure file.
severity: nit
resolution: startServer, discoverOnBackend and writeServerProject are in server_helpers_test.go; configure_helpers_test.go keeps its tag.
status: addressed
---
