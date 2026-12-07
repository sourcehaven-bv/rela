---
id: RR-WTBUV6I
type: review-response
title: No end-to-end accept case for app.about
finding: Running the package validator directly dropped the only case where a valid app.about passes rela's full ValidateConfig.
severity: minor
resolution: TestCLI_ChecksUIKeys now also checks that a valid quick_entry and app.about pass ValidateConfig.
status: addressed
---
