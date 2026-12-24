---
id: RR-EQ8H5GH
type: review-response
title: 'No test shows what a failed read of a default gives'
finding: 'The plan claimed an error for every failed read, and no test checked it.'
severity: minor
resolution: '`TestFormDefaults_FailedRead` shows a 500 for a fixed id. For the user the shared resolver finds nothing, so the default is left out; the plan now says so.'
status: addressed
---
