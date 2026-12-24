---
id: RR-SWWDV1J
type: review-response
title: 'A POST that names a form and a list still writes'
finding: '`form` in a POST body was dropped without an error, so the list assign ran. The plan says a POST with a form is refused.'
severity: minor
resolution: 'A POST with `form` answers 400. `TestFormDefaults_Requests` covers it with and without a list.'
status: addressed
---
