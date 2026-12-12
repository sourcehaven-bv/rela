---
id: RR-QIT3K92
type: review-response
title: 'Design: comment hook location'
finding: Hook must cover every Add caller without growing the entitymanager write path.
severity: significant
resolution: comments.WithAddedHook option at NewService; called after a successful add with the Target only; implemented in appbuild with a pile-only cascade entry.
status: addressed
---
