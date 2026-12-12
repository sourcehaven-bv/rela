---
id: RR-CPLXPTE
type: review-response
title: TestUIStaysInRelaDeck fails on untracked leftovers
finding: os.Stat on frontend fails where node_modules was left behind.
severity: significant
resolution: The test now asks git ls-files for tracked files under the extracted roots.
status: addressed
---
