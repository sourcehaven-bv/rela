---
id: RR-NH12OFX
type: review-response
title: 'A search with many matches uses much memory'
finding: 'The index search reads the stored type of every match, and a search has no cap on its matches.'
severity: significant
resolution: 'The type comes with the sort keys, so no document is read. An index search with 200,000 matches allocated 270 MB instead of 2.8 GB in total. No cap was added. The memory that is left is a remaining risk in the ticket.'
status: addressed
---
