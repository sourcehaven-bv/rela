---
id: RR-06RMBMN
type: review-response
title: Convert then remove type widens access
finding: Content converted away from a restricted type became readable once that type was removed from the schema.
severity: significant
resolution: The type change must be an update with only updates before it; a conversion records a rename and stays refused. Documented in the ACL security guide.
status: addressed
---
