---
id: RR-KXOYII6
type: review-response
title: Stranded flow run carries the definition read error
finding: flowengine.flowOf wrapped any Runs.Definition error in ErrStranded, which maps to flowview.ErrConflict, so a SQL driver error reached show_flow_run and complete_flow_step.
severity: significant
resolution: flowOf wraps ErrStranded only around flowrun.ErrNotFound; any other definition read error is returned unwrapped and hidden as a fault.
status: addressed
---
