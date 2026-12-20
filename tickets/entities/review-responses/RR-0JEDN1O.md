---
id: RR-0JEDN1O
type: review-response
title: Bad relate.from may add a misleading grant error
finding: An unknown relate.from returns early in relate; the reviewer expected grantOutput to then report a grant on the default direction.
severity: minor
resolution: 'Checked: the grant check runs only on a clean load, so no second error appears. Added TestParse_RelateBadFromReportsOnlyFrom to pin it.'
status: addressed
---
