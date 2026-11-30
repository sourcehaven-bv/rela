---
id: RR-44MFC2T
type: review-response
title: Live replay mux no longer serves the UI routes
finding: 'Code review: liveReplayChain built its mux from registerAPIV1Routes only; the UI routes left that function so a future live shape on them would replay as 404.'
severity: significant
resolution: 'Addressed: liveReplayChain takes the UI and calls ui.MountAPI on the replay mux; a headless router replays only the v1 routes.'
status: addressed
---
