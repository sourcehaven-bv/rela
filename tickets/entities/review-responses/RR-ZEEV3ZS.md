---
id: RR-ZEEV3ZS
type: review-response
title: Listing piles creates the declared piles
finding: A proposing caller's list_piles wrote one row per declared pile.
severity: minor
resolution: 'A list makes no write in proposal mode, and every writing method of the piles service refuses. Test: TestService_ProposalMode.'
status: addressed
---
