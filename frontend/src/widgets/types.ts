import type { Component } from 'vue'
import type { PropertyDef, AttachmentInfo } from '@/types'
import type { RowIssue } from './rowIssues'

export type { RowIssue }

// PropertyType mirrors PropertyDef['type'] from the metamodel schema.
// Kept as a named alias so widget entries can declare which property
// types they support; if PropertyDef['type'] gains a member, widgets
// that need updating surface as type errors here.
type PropertyType = PropertyDef['type']

// Widget render mode. Strict union: `'inline-edit'` is reserved for
// TKT-IHCY7 and is not part of this contract yet — widening the union
// when it lands forces every widget consumer to be re-examined.
type WidgetMode = 'display' | 'edit'

// WidgetProps is the contract every property widget accepts. Cross-cutting
// concerns (disabled, error, etc.) are first-class so widgets never reach
// into an untyped options blob for them; options carries only genuinely
// widget-specific config.
//
// `mode` is REQUIRED and has no default. Every consumer must pass it
// explicitly; that includes test mounts. A default would be silently
// load-bearing on every form (RR-UD1I).
//
// `propertyDef` is typically present in edit mode (forms have the schema
// entry) and may be absent in display mode (cards/list resolve widgets
// via WidgetRoutingHint, not a real PropertyDef). Widgets that need
// schema info in display mode must tolerate its absence.
export interface WidgetProps<T = unknown> {
  modelValue: T
  // The widget's render mode. Required.
  mode: WidgetMode
  propertyDef?: PropertyDef
  // The field's wire-level property binding (the metamodel property
  // name). Required so Badge style lookup is deterministic across all
  // call sites; passing '' is acceptable for fields with no semantic
  // binding (RR-UD2D).
  propertyName: string
  disabled?: boolean
  required?: boolean
  error?: string
  id?: string
  // The field's label, for a control no `<label for>` names: a display-mode
  // checkbox, or one in a label/value row whose label is not a `<label>`.
  // A checkbox carries no text of its own, so without it a screen reader
  // reads it by its value, "on". Text widgets ignore it: their value is
  // their content.
  label?: string
  placeholder?: string
  help?: string
  // Accessibility wiring handed down by FieldShell through its slot. The shell
  // renders the help and error text and owns their ids, but cannot reach across
  // the component boundary to associate them with the control -- so the widget
  // puts them on the element it actually renders.
  //
  // Both are optional and absent outside a form: `mode: 'display'` and the
  // shell-less call sites (cards, list cells) pass neither.
  describedBy?: string
  // Whether the field is in error, for `aria-invalid`. Distinct from `error`,
  // which is the message TEXT: a widget needs the boolean to mark the control
  // and the shell needs the text to render it.
  invalid?: boolean
  // Sparse per-option allow map (select / multi-select). Only `false`
  // entries appear; absent keys default to allowed.
  optionVerdicts?: Record<string, boolean>
  // Allowed status transitions keyed by current value (select only).
  transitions?: Record<string, string[]>
  // Attachment metadata for a `file`-type property, sourced from the
  // entity's `_attachments` map. The LIST of files currently on the
  // property (a property may hold several when `max` > 1); empty/absent
  // when none. The file widget renders download links / previews from it.
  // Ignored by non-file widgets.
  attachments?: AttachmentInfo[]
  // The property's metamodel `max`. Only the file widget reads it, as the
  // attachment cap (default 1): replace at 1, add-up-to-max above. On an
  // integer `max` is the highest allowed value instead, which NumberWidget
  // reads from `propertyDef` (TKT-BRAM1A); callers pass this prop for every
  // type, so a non-file widget must not read it.
  max?: number
  // Owning entity type. Two consumers: the file widget builds the
  // upload/delete URL from it, and the enum widgets pass it as the
  // disambiguator for enum-label resolution (getEnumLabel) when the same
  // property name exists on multiple types. Optional — FieldRenderer forwards
  // the form's entity type; widgets that don't need it ignore it.
  entityType?: string
  // Owning entity ID, supplied to the file widget for the upload/delete URL
  // in edit mode. Optional — present only on the file-property edit path.
  //
  // ABSENT means create mode (the create route sets no entity id), which is
  // what puts the file widget into STAGED mode: there is no id to upload
  // against yet, because an attachment cannot be written before the entity
  // row exists (TKT-7K3BJF). It is genuinely `undefined` here — not a
  // sentinel; see RR-QTCKCW.
  entityId?: string
  // Files the user picked in create mode that are not yet uploaded. Owned by
  // the host form (they must survive this widget re-rendering) and pushed
  // back through `update:staged-files`. Ignored in edit mode, where a pick
  // uploads immediately.
  stagedFiles?: File[]
  // Server findings inside a `rows` value, each at its row. Only RowsWidget
  // reads it.
  rowIssues?: RowIssue[]
}

// WidgetRoutingHint is a lightweight description used by the view-side
// rendering path to pick a widget without inventing a fake PropertyDef
// (RR-UD2B). Forms still resolve via the real PropertyDef they own.
//
// `kind` maps to the same widget bucket defaultWidgetFor would have
// picked, but is explicit instead of being inferred from a synthetic
// shape that lies about being a schema entry.
export type WidgetHintKind =
  | 'text'
  | 'text-list'
  | 'enum'
  | 'enum-list'
  | 'boolean'
  | 'date'
  | 'datetime'
  | 'integer'
  | 'rrule'
  | 'url'

// DenseHintKind adds the kinds only a dense, read-only surface may route to.
// They resolve to display-only components, so they are kept out of
// WidgetHintKind, which edit-capable callers (SectionEditForm) also resolve.
//
// 'file': a file value as names and download links, never FileWidget's
// <img> previews (one request per image per cell).
// 'image': the file of a `display: {image: true}` property as a small
// thumbnail. The schema asked for it, so the request per row is intended;
// the image is lazy-loaded, so only visible rows fetch it.
export type DenseHintKind = WidgetHintKind | 'file' | 'image'

export interface WidgetRoutingHint {
  kind: WidgetHintKind
  // The field's wire-level property binding -- forwarded to widgets as
  // their `propertyName` prop.
  propertyName: string
}

export interface WidgetEntry {
  component: Component
  // Advisory only: a mismatch logs a console.warn but the widget still
  // renders. Tightening to a hard reject is a deliberate follow-up.
  supportedPropertyTypes?: PropertyType[]
}

export interface WidgetRegistry {
  register(name: string, entry: WidgetEntry): void
  // Form-side resolution: caller has a real schema entry. The historical
  // multi-axis fallback (list -> multi-select, values -> select, etc.)
  // applies via defaultWidgetFor.
  resolve(name: string | undefined, propertyDef?: PropertyDef): Component
  // View-side resolution: caller has wire-level field metadata, not a
  // schema entry. Hint is explicit; no schema lookup is involved
  // (RR-UD2B / RR-UD2A).
  resolveFromHint(hint: WidgetRoutingHint): Component
  // Dense-surface resolution (list/table cells, card fields). Adds the
  // display-only kinds of DenseHintKind on top of resolveFromHint.
  resolveDense(hint: { kind: DenseHintKind; propertyName: string }): Component
}
