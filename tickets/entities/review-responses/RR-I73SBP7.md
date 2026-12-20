---
id: RR-I73SBP7
type: review-response
title: Stored computed values were judged as caller writes
finding: 'A fields: all copy carries computed values from the source face, so a differing computed value was refused as a read-only field write nobody authored.'
severity: significant
resolution: changedProperties skips names readOnly reports; TestChangedProperties_SkipsUnauthoredNames.
status: addressed
---
