package audit

import (
	"context"
	"fmt"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/principal"
)

// Attachment write denials are recorded by every attachment ingress (the
// data-entry upload/delete routes and the MCP attachment tools). The record
// shapes live here, beside [ElevationRecorder], so the ingresses cannot drift
// apart: an operator filtering `op == "denied-write"` must see the same
// summary whichever surface refused the write.
//
// Both are [OpDeniedWrite] and carry `op=attachment-write` in the summary. The
// ACL denial and the policy rejection are the same op on purpose, so a filter
// catches both without knowing there are two (TKT-6O8D0L).

// AttachmentWriteDenied returns the record for an attachment write the ACL
// refused before any bytes were stored. reason, ruleKind and ruleID come from
// the ACL decision.
func AttachmentWriteDenied(ctx context.Context, entityType, entityID, reason, ruleKind, ruleID string) Record {
	return Record{
		Time:        time.Now().UTC(),
		Op:          OpDeniedWrite,
		Subject:     &Subject{Kind: "entity", Type: entityType, ID: entityID},
		Principal:   principal.From(ctx),
		TriggeredBy: TriggeredByFrom(ctx),
		AssertedBy:  AssertedByFrom(ctx),
		Summary: fmt.Sprintf("denied: %s (rule_kind=%s rule_id=%s op=attachment-write)",
			reason, ruleKind, ruleID),
	}
}

// AttachmentRejected returns the record for an upload the attachment
// processor refused: a disallowed MIME type, or a failed or positive scan
// (TKT-6O8D0L, CONTROL-8-15). A refused upload may be an attempt to place a
// disallowed file or malware in the project, which is the forensic question
// the audit log exists to answer.
func AttachmentRejected(ctx context.Context, entityType, entityID, property, fileName, reason string) Record {
	return Record{
		Time:        time.Now().UTC(),
		Op:          OpDeniedWrite,
		Subject:     &Subject{Kind: "entity", Type: entityType, ID: entityID},
		Principal:   principal.From(ctx),
		TriggeredBy: TriggeredByFrom(ctx),
		AssertedBy:  AssertedByFrom(ctx),
		Summary: fmt.Sprintf("rejected upload %q to property %q: %s (op=attachment-write)",
			fileName, property, reason),
	}
}

// AttachRendered returns the [OpAttachRender] record for a file
// rela.attach_render stored. source names what was rendered, such as
// `document="audit-report" entry="AUD-1" format="pdf"`. face is the face of
// the entity that got the file, empty for an unfaced type.
func AttachRendered(
	ctx context.Context, entityType, entityID, face, property, fileName, sha256 string, size int64, source string,
) Record {
	return Stamp(ctx, Record{
		Time:        time.Now().UTC(),
		Op:          OpAttachRender,
		Subject:     &Subject{Kind: "entity", Type: entityType, ID: entityID, Face: face},
		Principal:   principal.From(ctx),
		TriggeredBy: TriggeredByFrom(ctx),
		AssertedBy:  AssertedByFrom(ctx),
		Summary: fmt.Sprintf("property=%q file=%q sha256=%s size=%d %s",
			property, fileName, sha256, size, source),
	})
}

// ChannelFileRejected returns the record for a file posted with a channel
// message that the attachment policy of its property refused. It is the
// same op and summary shape as [AttachmentRejected], so a filter on
// refused uploads sees channel files too. The subject is the channel's
// anchor; channel names the channel.
func ChannelFileRejected(
	ctx context.Context, anchorID, channel, property, fileName, reason string,
) Record {
	return Record{
		Time:        time.Now().UTC(),
		Op:          OpDeniedWrite,
		Subject:     &Subject{Kind: "entity", ID: anchorID},
		Principal:   principal.From(ctx),
		TriggeredBy: TriggeredByFrom(ctx),
		AssertedBy:  AssertedByFrom(ctx),
		Summary: fmt.Sprintf("rejected upload %q to channel %s property %q: %s (op=channel-file-write)",
			fileName, channel, property, reason),
	}
}
