---
id: RR-KVHYCX9
type: review-response
title: Detach error messages named the raw address unlike storeScriptFile
finding: Detach named the script's raw string; attach names the resolved face.
severity: significant
resolution: 'describeDetachFailure now takes the resolved face (target.Ref) as storeScriptFile does. A shared helper was not extracted: the overlap is three cases and the messages differ by op.'
status: addressed
---
