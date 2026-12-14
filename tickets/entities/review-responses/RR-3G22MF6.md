---
id: RR-3G22MF6
type: review-response
title: YAML merge keys in client_baselines no longer load
finding: The unknown-key check refused the merge key, so a policy that shares restrictions through an anchor failed to load.
severity: significant
resolution: 'The check accepts a merge key and checks the keys it brings in. Test: TestClientBaseline_MergeKeys.'
status: addressed
---
