---
id: RR-7YZXOB2
type: review-response
title: Search agreement test has no faced related() grant
finding: The agreement test puts related() only on a faceless type; add one on the faced type, including a role held through role_relations.
severity: minor
resolution: The faced characterization already has a related() grant held through role_relations; the agreement test covers it, and storetest gained pgstore cases.
status: addressed
---
