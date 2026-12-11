---
id: RR-AZZHOL4
type: review-response
title: Refused keys incomplete and plimsoll field cap exceeded
finding: edit_form, detail_view and suggestions are single-type and unaddressed; List is at 24 of 25 fields.
severity: significant
resolution: edit_form, detail_view and suggestions are refused on a multi-type list (rows use each type default). entity_types and create_forms live in one embedded struct so List grows by one field.
status: addressed
---
