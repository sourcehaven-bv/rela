---
id: RR-7KSTL53
type: review-response
title: Locate mapping groups and inherited grants
finding: The mapping form of group_by lacked a position and inherited ACL grants were missed
severity: significant
resolution: Resolve group_by.property and select the effective type key separately for each grant block. Test both.
status: addressed
---
