---
id: RR-MXDKVDG
type: review-response
title: 'Design: config must be read per request'
finding: Shell boot and disable_custom_injection read data-entry.yaml, which is reloadable.
severity: significant
resolution: UIHost.Config is a func called per request (a.Cfg); TestSPAShellInjection covers the disabled flag.
status: addressed
---
