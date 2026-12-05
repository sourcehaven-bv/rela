---
id: RR-G11D4NH
type: review-response
title: External rows carry no rela keys
finding: An external system does not know rela row keys. If the connector passes its rows without a key cell every merge falls back to whole-value and the feature does nothing. The plan does not say who supplies theirs keys.
severity: significant
resolution: 'Plan and guide: the connector sets each theirs row''s key cell (for example from the remote row id; it must pass ValidRowKey). Mixed keyed and keyless sides fall back to whole-value; a test pins it.'
status: addressed
---
