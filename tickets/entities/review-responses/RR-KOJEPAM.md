---
id: RR-KOJEPAM
type: review-response
title: "Proxy misses HTTPException and leaks the connection"
finding: "BadStatusLine and similar escaped without a 502, and conn.close ran only on success."
severity: minor
resolution: "Catches OSError and HTTPException and closes in finally."
status: addressed
---
