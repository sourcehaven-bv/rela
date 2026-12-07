---
id: RR-27VFU9J
type: review-response
title: serverui has no tests; coverage floor fails
finding: internal/dataentry/serverui had 0% coverage under a 50% package floor.
severity: significant
resolution: serverui_test.go covers the tenant case and the SPA-present and SPA-absent paths (80% without the SPA build).
status: addressed
---
