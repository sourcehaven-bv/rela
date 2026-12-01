---
id: RR-LJ57I2J
type: review-response
title: htmlmd turns text < into visible &lt;
finding: FromHTML escapes the & of the &lt; the converter emits, so a < in text renders as &lt;. Mail text would be corrupted.
severity: significant
resolution: isEntity no longer keeps the escape on &lt; and &gt;. A test pins the round trip.
status: addressed
---
