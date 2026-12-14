---
id: RR-FRPZ1J9
type: review-response
title: Stopping the server can wait for a long query or lose records of a replaced configuration
finding: Closing the Postgres pool waits for every connection, and requests that outlived the shutdown grace were not cancelled. After a Configure save, the replaced services could still be stopping when the shared audit sink closed.
severity: significant
resolution: Requests that outlive the grace are cancelled. The server waits for replaced generations first, and gives up after 15 seconds with a warning. Tested in close_test.go and TestMain_ClosesTheServicesOnStop.
status: addressed
---
