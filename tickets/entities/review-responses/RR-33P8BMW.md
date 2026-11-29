---
id: RR-33P8BMW
type: review-response
title: "Any web page can use the proxy as the signed user"
finding: "The proxy signed requests from browser tabs and DNS-rebinding pages."
severity: minor
resolution: "Requests with a foreign Host or any Origin get 403; the docstring says local processes can act as the user. Verified with curl."
status: addressed
---
