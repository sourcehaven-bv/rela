---
id: RR-LKW6A32
type: review-response
title: Conflict re-read must keep other cells
finding: Re-reading after a 409 could replace rows of other cells and drop their fresh values.
severity: minor
resolution: The grid re-reads [date, date+1) for the cell's owner and replaces only those rows.
status: addressed
---
