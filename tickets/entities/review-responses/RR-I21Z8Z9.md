---
id: RR-I21Z8Z9
type: review-response
title: 'Code: run-as test changes process-wide state'
finding: 'TestServer_RefusesRunAsEnv called Main in the test process, which sets the default logger before refusing.'
severity: significant
resolution: 'The test runs Main in a subprocess again; the usage tests stay in process because each returns before Main sets any global.'
status: addressed
---
