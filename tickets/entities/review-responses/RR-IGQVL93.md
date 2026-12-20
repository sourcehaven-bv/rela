---
id: RR-IGQVL93
type: review-response
title: Avg scale depends on the data
finding: The designed scale (longest fraction averaged + 2) varies with the values, unlike the records avg which uses the declared scale + 2.
severity: significant
resolution: 'A decimal related property must declare scale; places = its scale + 2 (integer: 2), fixed at compile time and carried as RollupQuery.Places.'
status: addressed
---
