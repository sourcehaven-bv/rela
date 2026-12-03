---
id: RR-AT72RWN
type: review-response
title: 'Notices through the visibility reader'
finding: 'Raw-store notices diverged from DEC-QN21QLD and would leak hidden rows once an ACL exists.'
severity: significant
resolution: 'Design: notifier reads through the visibility reader bound to the desktop principal; test with a real ACL shows a hidden row yields no notice or badge.'
status: addressed
---
