---
id: RR-15VF22I
type: review-response
title: A live document render can receive a proposing client's refusal
finding: The singleflight key of a document render held only user and tool. A live caller who joined the render of the same user's proposing agent got its refusal, and the agent could get output rendered without its ceiling.
severity: significant
resolution: 'The key also holds the client type, scopes and write mode. Tests: TestRenderKey, TestRender_ConcurrentWriteModes.'
status: addressed
---
