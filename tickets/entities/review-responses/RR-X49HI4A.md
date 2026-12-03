---
id: RR-X49HI4A
type: review-response
title: 'GitHub token stored in the keychain'
finding: 'Device-flow token crossed the facade and sat in a 0644 preferences file.'
severity: significant
resolution: 'Design: gitclone stores and reads the token through the injected Keychain; HasToken and ClearToken only; prefs field migrated into the keychain and removed.'
status: addressed
---
