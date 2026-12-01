---
id: RR-7WILIG0
type: review-response
title: 'Threat model matches the UI route code'
finding: 'CISO review #1 (PROCEDURE-j5mq step 1): the threat model claimed every UI route sits behind the JWT gate and ACL, cited a WriteError mitigation that does not exist, and promised tests that were missing.'
severity: significant
resolution: 'DEC-QN21QLD, TKT-RW6JWNS and the UI.Mount godoc now state that /static/ and /_custom/ are outside the JWT gate and ACL (Host allowlist only), why that is acceptable, and that 500s go through Host.InternalError. Added TestRouter_UIAPIRouteRefusedWithoutIdentity and TestCustomFiles_RefusesEscapingSymlink.'
status: addressed
---
