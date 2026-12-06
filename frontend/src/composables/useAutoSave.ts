// useAutoSave: opt-in per-entity auto-save composable for data-entry forms.
//
// TKT-E6094 (this revision). Ported from the wip/autosave-TKT-18JS6 WIP
// commit with the following design-review-driven changes:
//
// * Relations channel — `scheduleRelationsChange()` marks a single
//   `relationsDirty` flag. The next debounce fire bundles relations
//   into the same PATCH (no separate request per channel). Builds the
//   body via a caller-supplied closure (`buildRelationsBody`) so the
//   composable stays Pinia-free and the form retains ownership of
//   `pendingCardChanges`.
// * Warning categorization — warnings emitted under inverse body keys
//   (TKT-GFQK's `direction: "incoming"`) are mapped back to the
//   widget-id key `${canonicalRelation}-incoming` via a caller-supplied
//   `inverseToCanonical` map.
// * `commitImmediately` returns a typed `CommitResult` and honors a
//   timeout. In-flight saves are aborted on timeout via AbortController.
// * No `If-Match` on PATCH. The entity ETag covers every field, so it
//   would refuse a save after ANY other edit. Each PATCH instead carries
//   per-field preconditions (TKT-2VDVHF): the version token of each field
//   it writes, as last seen from the server. On a 412 the composable merges
//   the conflicting fields three-way and retries; see `sendPatch`.
// * `lastSeenServer` is only updated from server responses
//   (via `mergeServerResponse`). The WIP wrote client-sent values
//   directly, which masked server-side automation drift.

import { ref, computed, type Ref } from 'vue'
import type { Entity, FieldConflicts, ModernRelationsField, Preconditions } from '@/types'
import { getEntity, type EntityPatch } from '@/api/entities'
import { ApiError, getErrorMessage } from '@/api/errors'
import { useEntitiesStore } from '@/stores/entities'
import { mergeProperty, mergeRelations, mergeText } from './autoSaveMerge'
import { t } from '@/i18n'
import { entityRef, refBareId, refFace } from '@/utils/entityRef'
import { deepEqual } from '@/utils/deepEqual'
import { rowIssuesByProperty } from '@/widgets/rowIssues'
import { useSchemaStore } from '@/stores/schema'
import { diffRows, pruneRowOps } from '@/utils/rowOps'
import type { RowIssue } from '@/widgets/types'

// Sentinel for "unset this property" pending entries. Distinct from
// undefined so we can tell apart "delete the key" from "set to
// undefined" (which the API treats the same as null/"").
const UNSET = Symbol('unset')

const SAVED_INDICATOR_MS = 1200
// Minimum time the 'saving' state stays visible. Even when a PATCH
// resolves in 50ms, the indicator holds 'saving' for this long so the
// user perceives a smooth idle → saving → saved transition.
const MIN_SAVING_VISIBLE_MS = 600
// PATCH attempts per save when preconditions fail. Each failed attempt
// either merges (someone else changed a field this save writes) or resends
// unchanged (someone else changed another field between the check and the
// write). Three is enough for a few concurrent editors; beyond it the save
// fails like any other error and the next edit tries again.
export const MAX_CONFLICT_ATTEMPTS = 3

// Functions rather than constants, so a message is built in the language
// shown when the conflict happens.
export const conflictMessage = (): string => t('form.autosave.fieldConflict')
export const contentConflictMessage = (): string => t('form.autosave.contentConflict')
const relationsConflictMessage = (): string => t('form.autosave.relationsConflict')
export const rowsChangedMessage = (): string => t('form.autosave.rowsChanged')

const INVALID_ROW_OP = 'https://rela.dev/errors/invalid_row_op'

// A merge base: the server value the local state derives from, and the
// version token the server issued for it. `token` is undefined when the
// server sent none, which disables the precondition for that field.
interface Base<T> {
  value: T
  token: string | undefined
}

// What one PATCH round wrote and what the conflict handling did to it.
interface SendResult {
  response: Entity
  written: { props: Set<string>; content: boolean; relations: boolean }
  // The relations body written, after any merge; undefined when the save
  // wrote none, including when the conflict handling dropped it.
  sentRelations: ModernRelationsField | undefined
  // The body written, and the editor text it was made from; they differ when
  // the body was merged with someone else's change. Undefined when the save
  // wrote no body.
  sentContent: string | undefined
  localContent: string | undefined
  // Their body, when it already held this save's edit and nothing was
  // written for it.
  absorbedContent: Base<string> | undefined
  // The content or relations written differ from the local edit, because
  // they were merged with someone else's change.
  mergedContent: boolean
  mergedRelations: boolean
  conflicts: Conflicts
  // Per rows property sent as row ops: the local list the ops were made
  // from. A held field takes it as its base, not the stored value, whose
  // other rows the form does not show.
  sentRows?: Record<string, unknown>
}

// How a body save is merged (see sendPatch).
interface SendBody {
  base?: Base<string>
  local?: string
}

// Fields a save could not write, with the bases they move to once the
// save's response is merged. Bases move there and not while resolving, so
// a save that finally fails leaves every base where the form still is.
interface Conflicts {
  props: string[]
  content: boolean
  relations: boolean
  // Per conflicting property: the other side's value and token.
  propBases: Record<string, Base<unknown>>
  // For a conflicting body: the other side's body and token, and the text
  // the editor shows (their clean hunks, our side of each conflict).
  contentBase?: Base<string>
  contentShown?: string
}

export type SaveStatus = 'idle' | 'saving' | 'saved' | 'error'

export interface AutoSaveWarning {
  code: string
  path?: string
  detail?: string
  direction?: 'outgoing' | 'incoming' | string
}

// Result of commitImmediately. `settled` is true if the chain
// resolved before the timeout; `error` is non-empty when any save
// rejected. The navigation guard inspects both.
export interface CommitResult {
  settled: boolean
  error?: string
}

interface PendingEntry {
  value: unknown | typeof UNSET
  enqueuedAt: number
}

// The entity an instance writes to. `id` is the address the PATCH names,
// face included when the host shows one face.
export interface AutoSaveTarget {
  type: string
  id: string
}

export interface AutoSaveOptions {
  // Fixed for the instance's lifetime (BUG-NSGD6OE). Pending edits, merge
  // bases and version tokens all belong to this one entity, so a host that
  // starts showing another entity builds a new instance. A target read at
  // fire time once sent an edit made on one entity to the next one the form
  // showed, and the conflict merge then wrote it there.
  target: AutoSaveTarget
  // Legacy single debounce. When set, applies to whichever channels
  // didn't get an explicit per-channel debounce. Defaults to 800.
  debounceMs?: number
  // Per-channel debounce overrides. When omitted, fall back to
  // debounceMs. EntityDetail's content-only instance uses 100ms here
  // so checkbox toggles feel instant; DynamicForm leaves both unset
  // and inherits the legacy 800ms.
  fieldDebounceMs?: number
  contentDebounceMs?: number
  dirtyWindowMs?: number
  // Seed the lastSeenServer baseline up-front so the first edit can
  // suppress no-op writes without waiting for a server round-trip.
  // Equivalent to calling recordServerSnapshot(entity) immediately
  // after construction. Any later recordServerSnapshot call fully
  // replaces this seed.
  initialServerSnapshot?: Entity
  // Channel disable flags. When a channel is disabled:
  //   * scheduleFieldSave/scheduleUnset/scheduleContentSave/scheduleRelationsChange
  //     throws an AutoSaveChannelDisabledError on call.
  //   * mergeServerResponse still updates lastSeenServer / lastSeenContent
  //     for the disabled channel (so a future re-enable wouldn't lose
  //     the baseline) but skips the apply* callback invocation.
  //   * commitImmediately needs no special guard — disabled channels
  //     never accrue pending state.
  // Re-enabling a channel mid-instance-lifetime is explicitly not
  // supported. Spin up a new instance.
  disablePropertyChannel?: boolean
  disableContentChannel?: boolean
  disableRelationsChannel?: boolean
  // Read-only refs into the form state, used by mergeServerResponse.
  // The composable never writes to these refs — it only inspects
  // shape — so callers fabricating a computed ref (e.g. EntityDetail's
  // content-only instance) is fine.
  formData: Ref<Record<string, unknown>>
  contentRef: Ref<string>
  // Direction mapping: inverse body key → canonical relation name.
  // Used to attribute warnings on inverse-keyed paths back to the
  // widget that owns them. Empty when the form has no incoming widgets.
  inverseToCanonical: Map<string, string>
  // Closure that returns the modern relations body to attach to the
  // next PATCH, or null/empty object when the relations Map is
  // pristine. Called once per fire that has `relationsDirty === true`.
  // Callers that disable the relations channel may pass a no-op (() => null).
  // Called when the PATCH is about to be sent, never earlier: the body is a
  // delta against the edges saved so far, so it must see every earlier save.
  buildRelationsBody: () => ModernRelationsField | null
  // Called with a relations body the server accepted, so the form can
  // advance the edges its next delta is computed against.
  onRelationsSaved?: (body: ModernRelationsField) => void
  // Apply callbacks invoked by mergeServerResponse and revertField.
  // The form decides whether to mutate formData; the composable does not.
  // Callers that disable the corresponding channel may pass a no-op closure;
  // these stay required at the type level so disabling is opt-in and
  // explicit rather than load-bearing on undefined-checks.
  applyServerProperty: (property: string, value: unknown) => void
  // `cause` says why: the body the server stored after a save, a body that
  // differs from the text the save was made from (a merge, or their body
  // that already held our edit), or a revert after a refused save. For
  // 'merged', `from` is the editor text the save was made from, so a host
  // can apply the difference to newer text. Co-editing applies only a merge
  // to the shared document (TKT-CJL604): a stored body or a revert is older
  // than what peers have typed since, and would erase it.
  applyServerContent: (content: string, cause: ServerContentCause, from?: string) => void
  // User-facing error surface (e.g., toast). Called once per save
  // failure that isn't superseded by a newer edit. The structured
  // `info` carries the HTTP status, the failing property (when
  // applicable), and the channel that originated the failure so a
  // host can dispatch on 401/403 distinctly from validation errors.
  // The arg is optional so existing callers (`(msg) => uiStore.error(msg)`)
  // ignore it silently. Set per call site inside the composable.
  onError: (msg: string, info?: AutoSaveErrorInfo) => void
  // Runs each save, retries included, so the page can order its reads
  // against it (useEntitySession.write). Saves are already serialized here;
  // without the hook a save simply runs.
  runWrite?: <T>(send: () => Promise<T>) => Promise<T>
  // Co-editing (TKT-CJL604). Called with `theirs`, the body a content 412
  // found. When it is the room's latest save, the room's document already
  // holds it, and this returns the document to send instead, on their token,
  // without a merge. Otherwise it returns null and the save merges. This is
  // the one exception to "a 412 is never read as the client's own write"
  // (BUG-04V034W), limited to the room's latest save; see collabRoom.ts.
  resendContent?: (theirs: string) => string | null
  // Called once a body save went through: the body stored, its token and
  // the body sent.
  onContentSaved?: (stored: string, token: string | undefined, sent: string) => void
}

type ServerContentCause = 'stored' | 'merged' | 'reverted'

export interface AutoSaveErrorInfo {
  status?: number
  property?: string
  channel?: 'property' | 'content' | 'relations'
}

class AutoSaveChannelDisabledError extends Error {
  constructor(channel: 'property' | 'content' | 'relations') {
    super(`useAutoSave: ${channel} channel is disabled on this instance`)
    this.name = 'AutoSaveChannelDisabledError'
  }
}

type WidgetId = `${string}-outgoing` | `${string}-incoming`

export function useAutoSave(opts: AutoSaveOptions) {
  const target: Readonly<AutoSaveTarget> = Object.freeze({ ...opts.target })
  const baseDebounceMs = opts.debounceMs ?? 800
  const fieldDebounceMs = opts.fieldDebounceMs ?? baseDebounceMs
  const contentDebounceMs = opts.contentDebounceMs ?? baseDebounceMs
  const relationsDebounceMs = baseDebounceMs
  const dirtyWindowMs = opts.dirtyWindowMs ?? 1500
  const propertyChannelEnabled = !opts.disablePropertyChannel
  const contentChannelEnabled = !opts.disableContentChannel
  const relationsChannelEnabled = !opts.disableRelationsChannel
  const entitiesStore = useEntitiesStore()
  const schemaStore = useSchemaStore()
  const runWrite = opts.runWrite ?? (<T>(send: () => Promise<T>) => send())

  const status = ref<SaveStatus>('idle')
  const lastError = ref<string | null>(null)
  const inFlightCount = ref(0)
  const pendingCount = ref(0)
  const fieldErrors = ref<Record<string, string>>({})
  const fieldWarnings = ref<Record<string, AutoSaveWarning>>({})
  const rowIssues = ref<Record<string, RowIssue[]>>({})
  const contentError = ref<string | null>(null)
  const contentWarning = ref<AutoSaveWarning | null>(null)
  const relationWarnings = ref<Partial<Record<WidgetId, AutoSaveWarning>>>({})

  // Last-seen server value per property — used for no-op suppression.
  // Written ONLY by recordServerSnapshot and mergeServerResponse — never
  // from client-sent values (S5 design-review fix).
  const lastSeenServer: Record<string, unknown> = {}
  let lastSeenContent = ''

  // Merge bases (TKT-2VDVHF). Unlike lastSeenServer, a base moves only when
  // the local state moves with it: when the form takes the server value, or
  // when a save of that field succeeds. A base that ran ahead of the form
  // would let the next save overwrite a change the user never saw.
  //
  // A 412 is never taken for the client's own write coming back. Tokens are
  // derived from the value, so "the server holds a value we wrote earlier"
  // cannot be told from "someone else wrote it back"; treating it as ours
  // overwrote their change without a merge (BUG-04V034W review). A late read
  // that would move a base backwards is kept out by the page's read order
  // (useEntitySession), not here.
  const propBase: Record<string, Base<unknown>> = Object.create(null)
  let contentBase: Base<string> = { value: '', token: undefined }
  let relationsBase: Base<Record<string, string[]>> = { value: {}, token: undefined }

  // A body written in a form the editor does not show yet, because the user
  // kept typing while it was in flight: `from` is the editor text it was made
  // from, `merged` what the server stores, `token` its version. The next save
  // rebases the editor text onto it, so the user's own write is not mistaken
  // for someone else's. Cleared once the editor takes a server body.
  let contentRebase: { from: string; merged: string; token: string | undefined } | null = null

  // Fields whose last save did not go through: refused as a conflict, or
  // failed. The form keeps the user's value on screen, with the error, until
  // they edit or revert the field, or a later save of it goes through, so no
  // later answer may put the server value over it while the error still
  // shows. A snapshot keeps them, so a host that reloads must keep their
  // values on screen (unsavedFields).
  const unsavedProps = new Set<string>()
  let contentUnsaved = false

  const pending: Record<string, PendingEntry> = Object.create(null)
  let pendingContent: { value: string; enqueuedAt: number } | null = null
  const timers: Record<string, ReturnType<typeof setTimeout>> = Object.create(null)
  let contentTimer: ReturnType<typeof setTimeout> | null = null

  // Relations channel: a single boolean (not per-relation). The form
  // owns the Map; the composable just remembers "kick the queue on
  // next debounce fire."
  let relationsDirty = false
  // Relations bodies sent and not yet answered. A body takes the dirty bit
  // when it is built, so an edit made while it is in flight sets the bit
  // again and is sent next, and a failed body hands the bit back.
  let relationsSending = 0
  let relationsTimer: ReturnType<typeof setTimeout> | null = null

  // Writes already taken off `pending` / `pendingContent` that are queued
  // behind another save or in flight. They are still unsaved local state,
  // so a response to an EARLIER save, or a fresh snapshot, must neither
  // apply over them nor move their base.
  const queuedProps: Record<string, number> = Object.create(null)
  let queuedContent = 0

  const lastCommitAt: Record<string, number> = Object.create(null)
  let queueTail: Promise<void> = Promise.resolve()

  // AbortController plumbing — used by commitImmediately on timeout.
  let currentAbort: AbortController | null = null

  let savedIndicatorTimer: ReturnType<typeof setTimeout> | null = null
  let savingStartedAt = 0
  let pendingStatusTimer: ReturnType<typeof setTimeout> | null = null

  function setStatus(next: SaveStatus, err?: string) {
    if (pendingStatusTimer) {
      clearTimeout(pendingStatusTimer)
      pendingStatusTimer = null
    }
    if (savedIndicatorTimer) {
      clearTimeout(savedIndicatorTimer)
      savedIndicatorTimer = null
    }
    if (status.value === 'saving' && next !== 'saving') {
      const elapsed = Date.now() - savingStartedAt
      const remaining = MIN_SAVING_VISIBLE_MS - elapsed
      if (remaining > 0) {
        pendingStatusTimer = setTimeout(() => {
          pendingStatusTimer = null
          applyStatus(next, err)
        }, remaining)
        return
      }
    }
    applyStatus(next, err)
  }

  function applyStatus(next: SaveStatus, err?: string) {
    status.value = next
    lastError.value = err ?? null
    if (next === 'saving') savingStartedAt = Date.now()
    if (next === 'saved') {
      savedIndicatorTimer = setTimeout(() => {
        if (status.value === 'saved') status.value = 'idle'
      }, SAVED_INDICATOR_MS)
    }
  }

  function isDirty(property: string): boolean {
    if (property in pending) return true
    if (property in timers) return true
    const last = lastCommitAt[property]
    if (last && Date.now() - last < dirtyWindowMs) return true
    return false
  }

  function isContentDirty(): boolean {
    if (pendingContent !== null) return true
    if (contentTimer !== null) return true
    const last = lastCommitAt['__content__']
    return !!(last && Date.now() - last < dirtyWindowMs)
  }

  function isRelationsDirty(): boolean {
    return relationsDirty || relationsTimer !== null || relationsSending > 0
  }

  // holds* report unsaved local state: scheduled, debouncing, or queued.
  function holdsProp(property: string): boolean {
    return (
      property in pending ||
      property in timers ||
      (queuedProps[property] ?? 0) > 0 ||
      unsavedProps.has(property)
    )
  }

  function holdsContent(): boolean {
    return pendingContent !== null || contentTimer !== null || queuedContent > 0 || contentUnsaved
  }

  // assertTarget refuses server state about any entity but the target. A
  // base taken from another entity would make the 412 merge treat that
  // entity's values as a concurrent edit and write over it. A faced target
  // also refuses another face of the same entity, which is another row. A
  // bare target accepts any face: the server picks it.
  function assertTarget(entity: Entity, source: string) {
    const face = refFace(target.id)
    const sameFace =
      face === '' || entity._self === undefined || refFace(entityRef(entity)) === face
    if (entity.type === target.type && refBareId(entity.id) === refBareId(target.id) && sameFace)
      return
    throw new Error(
      `useAutoSave: ${source} is ${entity.type}/${entity.id}, but this instance writes ${target.type}/${target.id}`
    )
  }

  function recordServerSnapshot(entity: Entity) {
    assertTarget(entity, 'snapshot')
    for (const k of Object.keys(lastSeenServer)) delete lastSeenServer[k]
    if (entity.properties) {
      for (const [k, v] of Object.entries(entity.properties)) {
        lastSeenServer[k] = v
      }
    }
    lastSeenContent = entity.content ?? ''

    // A field with unsaved local state keeps its base: that state derives
    // from the old one, not from whatever this snapshot carries.
    const versions = entity._versions
    for (const k of Object.keys(propBase)) if (!holdsProp(k)) delete propBase[k]
    for (const [k, token] of Object.entries(versions?.properties ?? {})) {
      if (!holdsProp(k)) propBase[k] = { value: entity.properties?.[k], token }
    }
    if (!holdsContent()) {
      contentBase = { value: entity.content ?? '', token: versions?.content }
      contentRebase = null
    }
    if (!isRelationsDirty()) {
      relationsBase = { value: { ...(entity.relations ?? {}) }, token: versions?.relations }
    }
  }

  // setContentBase moves the body's merge base to a body and token known to
  // be what the editor text derives from, unless the body holds unsaved
  // state. Co-editing calls it when the room's base moves: the room's
  // document derives from that body, whichever peer saved it. With
  // `resend`, a save of that body is still sent unless it equals the body
  // this instance last saw: a client joining a room whose base is not the
  // body it loaded sends the room's document on the room's token, so a body
  // stored outside the room since then comes back as a 412 and is merged.
  function setContentBase(content: string, token: string | undefined, resend = false) {
    if (holdsContent()) return
    contentBase = { value: content, token }
    if (!resend) lastSeenContent = content
    contentRebase = null
  }

  // contentBaseIfClean is the body and token the editor text derives from,
  // or null while the body holds unsaved state. A co-editing room is seeded
  // from it, so it must be a body the server stored.
  function contentBaseIfClean(): { content: string; token: string | undefined } | null {
    if (holdsContent()) return null
    return { content: contentBase.value, token: contentBase.token }
  }

  if (opts.initialServerSnapshot) {
    recordServerSnapshot(opts.initialServerSnapshot)
  }

  function scheduleFieldSave(property: string, value: unknown) {
    if (!propertyChannelEnabled) throw new AutoSaveChannelDisabledError('property')
    unsavedProps.delete(property)
    if (!(property in pending)) pendingCount.value++
    pending[property] = { value, enqueuedAt: Date.now() }
    if (timers[property]) clearTimeout(timers[property])
    timers[property] = setTimeout(() => fireDue(property), fieldDebounceMs)
  }

  function scheduleUnset(property: string) {
    if (!propertyChannelEnabled) throw new AutoSaveChannelDisabledError('property')
    unsavedProps.delete(property)
    if (!(property in pending)) pendingCount.value++
    pending[property] = { value: UNSET, enqueuedAt: Date.now() }
    if (timers[property]) clearTimeout(timers[property])
    timers[property] = setTimeout(() => fireDue(property), fieldDebounceMs)
  }

  // `debounceMs` overrides the channel's debounce for this call. One instance
  // can then serve both a discrete edit that should land at once (a checkbox
  // toggle) and typing, where a save per pause is enough.
  function scheduleContentSave(content: string, debounceMs = contentDebounceMs) {
    if (!contentChannelEnabled) throw new AutoSaveChannelDisabledError('content')
    contentUnsaved = false
    if (pendingContent === null) pendingCount.value++
    pendingContent = { value: content, enqueuedAt: Date.now() }
    if (contentTimer) clearTimeout(contentTimer)
    contentTimer = setTimeout(() => fireContent(), debounceMs)
  }

  function scheduleRelationsChange() {
    if (!relationsChannelEnabled) throw new AutoSaveChannelDisabledError('relations')
    relationsDirty = true
    if (relationsTimer) clearTimeout(relationsTimer)
    relationsTimer = setTimeout(() => fireRelations(), relationsDebounceMs)
  }

  /**
   * Fire `property` together with every other property whose debounce has
   * already elapsed, as ONE patch (TKT-7S5735 AC4).
   *
   * Merging is not an optimization here, it is a correctness property. An
   * accepted `clear_when_hidden` decision is a set of changes the user approved
   * together — the trigger's new value plus the unset of what it hid. Emitting
   * them as separate requests leaves a window in which the entity holds a state
   * the user never approved (trigger changed, dependent field still populated),
   * and if the second request fails that state is what persists.
   *
   * Scope note: this makes an approved DECISION atomic. It does not freeze the
   * form — an unrelated field edited while a confirm dialog is open still
   * debounces and saves on its own, because the gated proposal is not in
   * `pending` yet (that is the whole design). That write is independent of the
   * decision, so it is not part of the set being made atomic.
   *
   * Per-property semantics are preserved inside the batch:
   * - **no-op suppression** is evaluated per entry while building, and a batch
   *   in which every entry is suppressed sends nothing at all (rather than an
   *   empty `{properties:{}}` PATCH, which would be a new write where the
   *   unbatched code made none);
   * - **set/unset of the same property** cannot both appear, because `pending`
   *   is keyed by property and holds one entry — last write wins;
   * - **error attribution** fans out to every property in the batch. This is a
   *   real widening: one 422 now marks N fields. It is the accepted cost of
   *   atomicity, and the alternative (parsing the server's per-field paths back
   *   onto the batch) is what `categorizeWarnings` already does for warnings.
   */
  function fireDue(property: string, flushAll = false) {
    if (!pending[property]) return

    // Collect this property plus every other one that is DUE.
    //
    // Due means "its debounce window has elapsed", not "its timer has already
    // run". Two properties scheduled in the same tick both still hold live
    // timers when the first one fires, so keying off `timers[key]` would never
    // merge them — which is the common case this exists for (an accepted
    // clear_when_hidden decision schedules the trigger and the unset together).
    //
    // A property still absorbing keystrokes has a later deadline and is left
    // alone; pulling it in early would defeat the debounce it is waiting on.
    // `flushAll` overrides that for commitImmediately, where the user is
    // leaving and every pending edit must go out — as ONE patch, so navigating
    // away cannot half-apply a set of changes either.
    const now = Date.now()
    const batch: Array<{ property: string; entry: PendingEntry }> = []
    for (const key of Object.keys(pending)) {
      const entry = pending[key]
      if (!flushAll && key !== property && entry.enqueuedAt + fieldDebounceMs > now) continue
      batch.push({ property: key, entry })
    }

    for (const { property: key } of batch) {
      if (timers[key]) {
        clearTimeout(timers[key])
        delete timers[key]
      }
      delete pending[key]
      pendingCount.value = Math.max(0, pendingCount.value - 1)
    }

    // No-op suppression, per entry.
    const live = batch.filter(
      ({ property: key, entry }) =>
        entry.value === UNSET || !deepEqual(entry.value, lastSeenServer[key])
    )
    if (!live.length) return // every entry suppressed → no request at all

    const properties = live.filter(({ entry }) => entry.value !== UNSET)
    const unsets = live.filter(({ entry }) => entry.value === UNSET).map((e) => e.property)
    const enqueuedAtOf = new Map(live.map(({ property: key, entry }) => [key, entry.enqueuedAt]))
    const keys = live.map((e) => e.property)
    for (const key of keys) queuedProps[key] = (queuedProps[key] ?? 0) + 1
    let released = false
    const release = () => {
      if (released) return
      released = true
      for (const key of keys) if (--queuedProps[key] <= 0) delete queuedProps[key]
    }

    queueTail = queueTail.then(runPatch, runPatch)

    async function runPatch() {
      const ac = new AbortController()
      currentAbort = ac
      inFlightCount.value++
      setStatus('saving')
      let sentRelations: ModernRelationsField | null = null
      let sentRows: Record<string, unknown> = {}
      try {
        const patch: EntityPatch = {}
        if (properties.length) {
          patch.properties = Object.fromEntries(
            properties.map(({ property: key, entry }) => [key, entry.value])
          )
        }
        if (unsets.length) patch.properties_unset = unsets
        sentRows = toRowOps(patch)
        if (isEmptyPatch(patch) && !relationsDirty) {
          release()
          settleUnchangedRows(Object.keys(sentRows))
          setStatus('saved')
          return
        }
        // Bundle relations if dirty (C2: relations bundling table).
        sentRelations = attachRelations(patch)
        const result = await runWrite(() => sendPatch(patch, ac.signal))
        result.sentRows = sentRows
        release()
        // A relations body the conflict handling dropped was not written:
        // it stays held, and the finally block hands the bit back.
        if (sentRelations && result.sentRelations) {
          opts.onRelationsSaved?.(result.sentRelations)
          relationsSending--
          sentRelations = null
        }
        const response = result.response
        mergeServerResponse(response, result)
        setRowIssues(keys, [])
        categorizeWarnings(response.warnings)
        const now = Date.now()
        let nextErrors: Record<string, string> | null = null
        for (const key of keys) {
          lastCommitAt[key] = now
          if (fieldErrors.value[key]) {
            nextErrors ??= { ...fieldErrors.value }
            delete nextErrors[key]
          }
        }
        if (nextErrors) fieldErrors.value = nextErrors
        if (!reportConflicts(result, 'property')) setStatus('saved')
      } catch (err: unknown) {
        const message = getErrorMessage(err, t('form.saveFailed'))
        release()
        const rereadRows = isInvalidRowOp(err)
          ? await rereadRowsAfterRefusal(Object.keys(sentRows), ac.signal)
          : new Set<string>()
        // Attribute to every property in the batch whose intent is still the
        // latest — a field re-edited while this request was in flight has a
        // newer intent and must not be marked for this failure.
        let nextErrors: Record<string, string> | null = null
        let attributed: string | undefined
        for (const key of keys) {
          const newer = pending[key]
          if (newer && newer.enqueuedAt > (enqueuedAtOf.get(key) ?? 0)) continue
          if ((queuedProps[key] ?? 0) > 0) continue
          nextErrors ??= { ...fieldErrors.value }
          attributed ??= key
          if (rereadRows.has(key)) {
            nextErrors[key] = rowsChangedMessage()
            continue
          }
          nextErrors[key] = message
          unsavedProps.add(key)
        }
        if (nextErrors) {
          fieldErrors.value = nextErrors
          setRowIssues(
            keys.filter((k) => nextErrors !== null && k in nextErrors),
            err instanceof ApiError
              ? err.validationErrors.map((e) => ({
                  pointer: e.source?.pointer,
                  message: e.detail || e.message || message,
                  severity: 'error' as const,
                }))
              : []
          )
          const shown = attributed && rereadRows.has(attributed) ? rowsChangedMessage() : message
          setStatus('error', shown)
          opts.onError(shown, {
            status: getErrorStatus(err),
            property: attributed,
            channel: 'property',
          })
        }
      } finally {
        release()
        // A body still held here was not accepted: hand the bit back.
        if (sentRelations) {
          relationsSending--
          relationsDirty = true
        }
        inFlightCount.value--
        if (currentAbort === ac) currentAbort = null
      }
    }
  }

  function fireContent() {
    if (pendingContent === null) return
    const value = pendingContent.value
    pendingContent = null
    contentTimer = null
    pendingCount.value = Math.max(0, pendingCount.value - 1)

    if (value === lastSeenContent) return
    queuedContent++
    let released = false
    const release = () => {
      if (!released) queuedContent--
      released = true
    }

    queueTail = queueTail.then(runPatch, runPatch)

    async function runPatch() {
      const ac = new AbortController()
      currentAbort = ac
      inFlightCount.value++
      setStatus('saving')
      let sentRelations: ModernRelationsField | null = null
      try {
        // Rebase onto a body this instance wrote but the editor does not show
        // yet. If that does not merge, the old base stays, and the 412 that
        // follows takes the merge or conflict path.
        let base: Base<string> | undefined
        let text = value
        if (contentRebase) {
          const m = mergeText(contentRebase.from, value, contentRebase.merged)
          if (m.ok) {
            text = m.merged
            base = { value: contentRebase.merged, token: contentRebase.token }
          }
        }
        const patch: EntityPatch = { content: text }
        sentRelations = attachRelations(patch)
        const result = await runWrite(() => sendPatch(patch, ac.signal, { base, local: value }))
        release()
        // A relations body the conflict handling dropped was not written:
        // it stays held, and the finally block hands the bit back.
        if (sentRelations && result.sentRelations) {
          opts.onRelationsSaved?.(result.sentRelations)
          relationsSending--
          sentRelations = null
        }
        const response = result.response
        mergeServerResponse(response, result)
        categorizeWarnings(response.warnings)
        lastCommitAt['__content__'] = Date.now()
        contentError.value = null
        if (!reportConflicts(result, 'content')) setStatus('saved')
      } catch (err: unknown) {
        const message = getErrorMessage(err, t('form.saveFailed'))
        if (pendingContent === null && queuedContent <= 1) {
          contentUnsaved = true
          contentError.value = message
          setStatus('error', message)
          opts.onError(message, { status: getErrorStatus(err), channel: 'content' })
        }
      } finally {
        release()
        // A body still held here was not accepted: hand the bit back.
        if (sentRelations) {
          relationsSending--
          relationsDirty = true
        }
        inFlightCount.value--
        if (currentAbort === ac) currentAbort = null
      }
    }
  }

  function fireRelations() {
    if (!relationsDirty) return
    if (relationsTimer) {
      clearTimeout(relationsTimer)
      relationsTimer = null
    }
    queueTail = queueTail.then(runPatch, runPatch)

    async function runPatch() {
      // Built here, after every earlier queued save has landed: the body is
      // a delta against what those saves confirmed.
      if (!relationsDirty) return
      const body = opts.buildRelationsBody()
      if (!body || Object.keys(body).length === 0) {
        // Pristine — nothing to send. Clear the dirty bit; the form may
        // have rolled back its own state.
        relationsDirty = false
        return
      }
      relationsDirty = false
      relationsSending++
      let held = true
      const ac = new AbortController()
      currentAbort = ac
      inFlightCount.value++
      setStatus('saving')
      try {
        const patch: EntityPatch = { relations: body }
        const result = await runWrite(() => sendPatch(patch, ac.signal))
        if (result.sentRelations) {
          opts.onRelationsSaved?.(result.sentRelations)
          relationsSending--
          held = false
        }
        const response = result.response
        mergeServerResponse(response, result)
        categorizeWarnings(response.warnings)
        lastCommitAt['__relations__'] = Date.now()
        if (!reportConflicts(result, 'relations')) setStatus('saved')
      } catch (err: unknown) {
        const message = getErrorMessage(err, t('form.saveFailed'))
        setStatus('error', message)
        opts.onError(message, { status: getErrorStatus(err), channel: 'relations' })
      } finally {
        if (held) {
          relationsSending--
          relationsDirty = true
        }
        inFlightCount.value--
        if (currentAbort === ac) currentAbort = null
      }
    }
  }

  function isRowsProperty(property: string): boolean {
    return schemaStore.getEntityType(target.type)?.properties?.[property]?.type === 'rows'
  }

  function toRowOps(patch: EntityPatch): Record<string, unknown> {
    const sent: Record<string, unknown> = {}
    for (const [k, local] of Object.entries(patch.properties ?? {})) {
      if (!isRowsProperty(k)) continue
      const base = k in propBase ? propBase[k].value : lastSeenServer[k]
      const ops = diffRows(base, local)
      if (!ops) continue
      delete patch.properties?.[k]
      sent[k] = local
      if (ops.length) (patch.rows ??= {})[k] = ops
    }
    if (patch.properties && !Object.keys(patch.properties).length) delete patch.properties
    return sent
  }

  function settleUnchangedRows(rowsKeys: string[]) {
    for (const k of rowsKeys.filter((key) => !holdsProp(key))) {
      propBase[k] = { value: lastSeenServer[k], token: propBase[k]?.token }
      opts.applyServerProperty(k, lastSeenServer[k])
    }
  }

  async function rereadRowsAfterRefusal(
    rowsKeys: string[],
    signal: AbortSignal
  ): Promise<Set<string>> {
    if (!rowsKeys.length) return new Set()
    const fresh = await getEntity(target.type, target.id, {}, signal).catch(() => null)
    if (!fresh || refBareId(fresh.id) !== refBareId(target.id)) return new Set()
    for (const k of rowsKeys.filter((key) => !holdsProp(key))) {
      const value = fresh.properties?.[k]
      if (value === undefined) delete lastSeenServer[k]
      else lastSeenServer[k] = value
      propBase[k] = { value, token: fresh._versions?.properties[k] }
      opts.applyServerProperty(k, value)
    }
    return new Set(rowsKeys)
  }

  // preconditionsFor names, for each field the patch writes, the token of
  // its merge base. A field without a token (older server, or a snapshot
  // taken from a response that carries none) is sent unchecked.
  function preconditionsFor(patch: EntityPatch, bodyBase: Base<string>): Preconditions | undefined {
    const pre: Preconditions = {}
    const keys = [...Object.keys(patch.properties ?? {}), ...(patch.properties_unset ?? [])]
    for (const k of keys) {
      const token = propBase[k]?.token
      if (token !== undefined) (pre.properties ??= {})[k] = token
    }
    if (patch.content !== undefined && bodyBase.token !== undefined) pre.content = bodyBase.token
    if (patch.relations && relationsBase.token !== undefined) pre.relations = relationsBase.token
    return Object.keys(pre).length ? pre : undefined
  }

  /**
   * Send one save, resolving precondition failures (TKT-2VDVHF).
   *
   * A 412 with an EMPTY `conflicts` means another write landed between the
   * server's check and its write without touching the fields this save
   * names; the same request is resent. A 412 naming fields means someone
   * else changed them: the current entity is fetched and each named field
   * is merged against its base (see autoSaveMerge.ts). Fields that merge
   * cleanly are resent with fresh tokens; fields that cannot are dropped
   * from the request and reported, and nothing is written for them.
   *
   * The server never retries on the client's behalf, because only the
   * client holds the base needed to merge.
   *
   * `body.base` replaces the body's merge base for this save (see
   * contentRebase); `body.local` is the editor text a body save was made
   * from.
   */
  async function sendPatch(
    initial: EntityPatch,
    signal: AbortSignal,
    body: SendBody = {}
  ): Promise<SendResult> {
    let bodyBase = body.base ?? contentBase
    const localContent = body.local
    let absorbedContent: Base<string> | undefined
    let patch: EntityPatch = { ...initial }
    let pre = preconditionsFor(patch, bodyBase)
    let relationsBaseValue = relationsBase.value
    const conflicts: Conflicts = { props: [], content: false, relations: false, propBases: {} }
    let mergedContent = false
    let mergedRelations = false
    let fresh: Entity | null = null
    let rowsPruned = false
    for (let attempt = 1; ; attempt++) {
      if (fresh && isEmptyPatch(patch)) {
        // Every field resolved to "nothing to write". Answer with the state
        // just fetched so the form still takes the other side's values.
        return {
          response: fresh,
          written: writtenBy({}),
          sentRelations: undefined,
          sentContent: undefined,
          localContent,
          absorbedContent,
          mergedContent,
          mergedRelations,
          conflicts,
        }
      }
      try {
        const body = pre ? { ...patch, preconditions: pre } : patch
        const response = await entitiesStore.update(target.type, target.id, body, undefined, signal)
        assertTarget(response, 'save response')
        return {
          response,
          written: writtenBy(patch),
          sentRelations: patch.relations,
          sentContent: patch.content,
          localContent,
          absorbedContent,
          mergedContent,
          mergedRelations,
          conflicts,
        }
      } catch (err: unknown) {
        if (isInvalidRowOp(err) && patch.rows && !rowsPruned) {
          rowsPruned = true
          fresh = await fetchCurrent(patch, signal)
          patch = withPrunedRows(patch, fresh)
          continue
        }
        const failed = preconditionConflicts(err)
        if (!failed || !pre || attempt >= MAX_CONFLICT_ATTEMPTS) throw err
        await backoff(attempt, signal)
        if (isEmptyConflicts(failed)) continue
        fresh = await fetchCurrent(patch, signal)
        const next = resolveConflicts(
          patch,
          pre,
          fresh,
          failed,
          conflicts,
          bodyBase,
          relationsBaseValue
        )
        patch = next.patch
        pre = next.pre
        mergedContent ||= next.mergedContent
        bodyBase = next.bodyBase
        absorbedContent = next.absorbedContent ?? absorbedContent
        relationsBaseValue = next.relationsBaseValue
        mergedRelations ||= next.mergedRelations
      }
    }
  }

  // fetchCurrent reads the entity as it is now, bypassing the store cache.
  // It includes the outgoing relation targets the patch writes, because a
  // merged relations entry needs each target's type and the relations map
  // carries ids only.
  //
  // No `?world=`: the server then reads in its default world, which is the
  // view a PATCH computes its tokens in. Naming `default` instead is refused
  // with a 400 on a schema that declares worlds.
  async function fetchCurrent(patch: EntityPatch, signal: AbortSignal): Promise<Entity> {
    const outgoing = Object.keys(patch.relations ?? {}).filter(
      (k) => !opts.inverseToCanonical.has(k)
    )
    const fresh = await getEntity(
      target.type,
      target.id,
      outgoing.length ? { include: outgoing.join(',') } : {},
      signal
    )
    assertTarget(fresh, 'conflict refetch')
    return fresh
  }

  function resolveConflicts(
    patch: EntityPatch,
    pre: Preconditions,
    fresh: Entity,
    failed: FieldConflicts,
    conflicts: Conflicts,
    bodyBase: Base<string>,
    relationsBaseValue: Record<string, string[]>
  ): {
    patch: EntityPatch
    pre: Preconditions | undefined
    mergedContent: boolean
    mergedRelations: boolean
    bodyBase: Base<string>
    relationsBaseValue: Record<string, string[]>
    absorbedContent: Base<string> | undefined
  } {
    const next: EntityPatch = { ...patch }
    if (patch.properties) next.properties = { ...patch.properties }
    if (patch.properties_unset) next.properties_unset = [...patch.properties_unset]
    const preProps: Record<string, string> = { ...(pre.properties ?? {}) }
    const nextPre: Preconditions = { ...pre }
    const tokens = fresh._versions
    let nextBodyBase = bodyBase
    let nextRelationsBase = relationsBaseValue
    let absorbedContent: Base<string> | undefined
    let mergedContent = false
    let mergedRelations = false

    for (const k of Object.keys(failed.properties ?? {})) {
      const ours = next.properties && k in next.properties ? next.properties[k] : undefined
      const theirs = fresh.properties?.[k]
      const token = tokens?.properties[k]
      const decision = mergeProperty(propBase[k]?.value, ours, theirs, deepEqual)
      if (decision.kind === 'write' && token !== undefined) {
        preProps[k] = token
        continue
      }
      if (next.properties) delete next.properties[k]
      if (next.properties_unset)
        next.properties_unset = next.properties_unset.filter((u) => u !== k)
      delete preProps[k]
      // 'same' needs no base here: the response carries their value, which
      // the form takes like any other server value.
      if (decision.kind === 'conflict') {
        conflicts.props.push(k)
        conflicts.propBases[k] = { value: theirs, token }
      }
    }
    if (next.properties && !Object.keys(next.properties).length) delete next.properties
    if (next.properties_unset && !next.properties_unset.length) delete next.properties_unset

    const resend =
      failed.content && next.content !== undefined && tokens
        ? (opts.resendContent?.(fresh.content ?? '') ?? null)
        : null
    if (resend !== null && tokens) {
      // The room wrote their body, so the room's document already holds it:
      // send the document as it is now.
      next.content = resend
      nextPre.content = tokens.content
      nextBodyBase = { value: fresh.content ?? '', token: tokens.content }
      mergedContent = resend !== patch.content
    } else if (failed.content && next.content !== undefined) {
      const theirs = fresh.content ?? ''
      const m = mergeText(bodyBase.value, next.content, theirs)
      delete next.content
      delete nextPre.content
      if (m.ok && m.merged === theirs) {
        // Their body already holds our edit: nothing to write.
        mergedContent = true
        absorbedContent = { value: theirs, token: tokens?.content }
      } else if (m.ok && tokens) {
        mergedContent = m.merged !== patch.content
        next.content = m.merged
        nextPre.content = tokens.content
        // The resend is checked against their body, so a further 412 in
        // this save merges against it too; the original base would read the
        // lines just merged in as a conflict.
        nextBodyBase = { value: theirs, token: tokens.content }
      } else {
        // Unmergeable, or merged without a token to guard the resend.
        conflicts.content = true
        conflicts.contentBase = { value: theirs, token: tokens?.content }
        conflicts.contentShown = m.ok ? patch.content : m.oursInConflicts
      }
    }

    if (failed.relations && next.relations) {
      const merged = tokens
        ? mergeRelations(
            relationsBaseValue,
            next.relations,
            fresh.relations ?? {},
            (key) => opts.inverseToCanonical.has(key),
            (id) => fresh.included?.[id]?.type
          )
        : null
      if (merged && tokens) {
        next.relations = merged
        nextPre.relations = tokens.relations
        mergedRelations = true
        // As for the body: a further 412 merges against their lists.
        nextRelationsBase = { ...(fresh.relations ?? {}) }
      } else {
        delete next.relations
        delete nextPre.relations
        conflicts.relations = true
      }
    }

    if (Object.keys(preProps).length) nextPre.properties = preProps
    else delete nextPre.properties
    return {
      patch: next,
      pre: Object.keys(nextPre).length ? nextPre : undefined,
      mergedContent,
      mergedRelations,
      bodyBase: nextBodyBase,
      relationsBaseValue: nextRelationsBase,
      absorbedContent,
    }
  }

  // reportConflicts surfaces fields a save could not write. Returns true when
  // there were any, so the caller shows the error state instead of 'saved'.
  function reportConflicts(result: SendResult, channel: AutoSaveErrorInfo['channel']): boolean {
    const { props, content, relations } = result.conflicts
    if (!props.length && !content && !relations) return false
    if (props.length) {
      const next = { ...fieldErrors.value }
      for (const k of props) next[k] = conflictMessage()
      fieldErrors.value = next
    }
    if (content) contentError.value = contentConflictMessage()
    const message = content
      ? contentConflictMessage()
      : props.length
        ? conflictMessage()
        : relationsConflictMessage()
    setStatus('error', message)
    opts.onError(message, {
      status: 412,
      property: props[0],
      channel: content ? 'content' : props.length ? 'property' : relations ? 'relations' : channel,
    })
    return true
  }

  // attachRelations is called from fireDue/fireContent to bundle
  // the relations body when relationsDirty is set. Mutates `patch` in
  // place and takes the dirty bit (see relationsSending); the runPatch
  // caller confirms the body or hands the bit back. Returns the attached body, or null.
  function attachRelations(patch: EntityPatch): ModernRelationsField | null {
    if (!relationsDirty) return null
    const body = opts.buildRelationsBody()
    if (!body || Object.keys(body).length === 0) {
      // Pristine — drop the dirty flag without emitting a key.
      relationsDirty = false
      if (relationsTimer) {
        clearTimeout(relationsTimer)
        relationsTimer = null
      }
      return null
    }
    patch.relations = body
    relationsDirty = false
    relationsSending++
    if (relationsTimer) {
      clearTimeout(relationsTimer)
      relationsTimer = null
    }
    return body
  }

  // categorizeWarnings consumes the server response's warnings and
  // routes each to the appropriate UI surface.
  function categorizeWarnings(warnings: AutoSaveWarning[] | undefined) {
    dropRowWarnings()
    if (!warnings || warnings.length === 0) return
    for (const w of warnings) {
      const path = w.path ?? ''
      const propMatch = path.match(/^\/properties\/([^/]+)/)
      const inRows = rowIssuesByProperty([
        { pointer: path, message: w.detail ?? w.code, severity: 'warning' },
      ])
      for (const [prop, issues] of Object.entries(inRows)) {
        rowIssues.value = {
          ...rowIssues.value,
          [prop]: [...(rowIssues.value[prop] ?? []), ...issues],
        }
      }
      if (Object.keys(inRows).length > 0) continue
      if (propMatch) {
        fieldWarnings.value = { ...fieldWarnings.value, [propMatch[1]]: w }
        continue
      }
      const unsetMatch = path.match(/^\/properties_unset\/(\d+)/)
      if (unsetMatch) {
        // Index-keyed; no field name on the path. Surface against
        // unsetWarnings indexed by position via a fallback key.
        fieldWarnings.value = { ...fieldWarnings.value, [`__unset_${unsetMatch[1]}`]: w }
        continue
      }
      if (path === '/content' || path.startsWith('/content/')) {
        contentWarning.value = w
        continue
      }
      const relMatch = path.match(/^\/relations\/([^/]+)/)
      if (relMatch) {
        const bodyKey = relMatch[1]
        const direction = w.direction === 'incoming' ? 'incoming' : 'outgoing'
        const canonical =
          direction === 'incoming' ? (opts.inverseToCanonical.get(bodyKey) ?? bodyKey) : bodyKey
        const widgetId = `${canonical}-${direction}` as WidgetId
        relationWarnings.value = { ...relationWarnings.value, [widgetId]: w }
        continue
      }
      // Unrecognized — leave for console; no UI surface.
    }
  }

  // `sent` describes the save this response answers, when there was one; it
  // decides which merge bases may move (see propBase).
  function mergeServerResponse(entity: Entity, sent?: SendResult) {
    // Defence in depth: a disabled channel must not have any pending
    // state. If it does, schedule* slipped past the throw guard or a
    // previous call mutated this instance directly. Either way, fail
    // loud — the disabled-channel invariant is load-bearing for the
    // EntityDetail content-only instance.
    if (
      !propertyChannelEnabled &&
      (Object.keys(pending).length > 0 || Object.keys(timers).length > 0)
    ) {
      throw new Error('useAutoSave: property channel disabled but pending state observed')
    }
    if (!contentChannelEnabled && (pendingContent !== null || contentTimer !== null)) {
      throw new Error('useAutoSave: content channel disabled but pending state observed')
    }
    if (!relationsChannelEnabled && (relationsDirty || relationsTimer !== null)) {
      throw new Error('useAutoSave: relations channel disabled but pending state observed')
    }

    const versions = entity._versions
    const conflicted = new Set(sent?.conflicts.props ?? [])
    const sentRows = sent?.sentRows ?? {}
    // A field's base follows the form: it moves when the form takes the
    // server value, or when this response answers a save of that field.
    const moveBase = (k: string, value: unknown, applied: boolean) => {
      if (conflicted.has(k)) {
        // "Edit it again to overwrite": the next save of k is checked
        // against their value, which the user has now been told about.
        const theirs = sent?.conflicts.propBases[k]
        if (theirs) propBase[k] = theirs
        if (!holdsProp(k)) unsavedProps.add(k)
        return
      }
      // A save of k went through: whatever an earlier one left held is
      // settled.
      if (sent?.written.props.has(k)) unsavedProps.delete(k)
      if (!versions) return
      if (applied || sent?.written.props.has(k)) {
        const base = !applied && k in sentRows ? sentRows[k] : value
        propBase[k] = { value: base, token: versions.properties[k] }
      }
    }

    if (entity.properties) {
      for (const [k, v] of Object.entries(entity.properties)) {
        // S5: always update lastSeenServer from server, regardless of dirty.
        // Done even when the property channel is disabled so the
        // baseline stays valid for any later re-init.
        lastSeenServer[k] = v
        // Only mutate formData for non-dirty fields. Skip entirely
        // when the property channel is disabled — the caller doesn't
        // own a writable formData ref for properties in that case. A
        // conflicting field keeps the user's value on screen.
        const apply = propertyChannelEnabled && !holdsProp(k) && !conflicted.has(k)
        if (apply) opts.applyServerProperty(k, v)
        moveBase(k, v, apply)
      }
      // Properties that disappeared from the server response (server-
      // side unset by automation): clear them locally too, but only
      // when the field isn't dirty and the channel is enabled.
      for (const k of Object.keys(lastSeenServer)) {
        if (!(k in entity.properties) && !holdsProp(k)) {
          const apply = propertyChannelEnabled && !conflicted.has(k)
          if (apply) opts.applyServerProperty(k, undefined)
          delete lastSeenServer[k]
          moveBase(k, undefined, apply)
        }
      }
      // Declared properties that are unset on both sides carry a token too.
      for (const k of Object.keys(versions?.properties ?? {})) {
        if (k in entity.properties || k in propBase) continue
        moveBase(k, undefined, !holdsProp(k))
      }
    }
    // A body save that went through settles whatever an earlier one held.
    if (sent?.written.content && !sent.conflicts.content) {
      contentUnsaved = false
      // A save still waiting to send the body just stored would repeat it.
      // Co-editing schedules one when the room's base moves during a save.
      // Not while another body save is queued: that one may send a
      // different body, and the waiting save restores this one after it.
      if (
        pendingContent !== null &&
        queuedContent === 0 &&
        (pendingContent.value === sent.sentContent || pendingContent.value === entity.content)
      ) {
        if (contentTimer) clearTimeout(contentTimer)
        contentTimer = null
        pendingContent = null
        pendingCount.value = Math.max(0, pendingCount.value - 1)
      }
    }
    if (entity.content !== undefined) {
      if (!holdsContent()) {
        // Baseline always updates; apply callback skipped when the
        // content channel is disabled.
        lastSeenContent = entity.content
        contentRebase = null
        const conflict = sent?.conflicts.contentBase
        if (conflict) {
          // The editor shows their clean hunks with our side of each
          // conflict, and the base is their body: the next save overwrites
          // only the regions that conflicted.
          if (contentChannelEnabled)
            opts.applyServerContent(
              sent?.conflicts.contentShown ?? entity.content,
              'merged',
              sent?.localContent
            )
          contentBase = conflict
          contentUnsaved = true
        } else {
          // A body other than the text the save was made from was merged
          // with, or absorbed by, someone else's change.
          const from = sent?.localContent
          if (contentChannelEnabled) {
            if (from !== undefined && from !== entity.content)
              opts.applyServerContent(entity.content, 'merged', from)
            else opts.applyServerContent(entity.content, 'stored')
          }
          if (versions) contentBase = { value: entity.content, token: versions.content }
        }
      } else if (sent?.written.content && versions) {
        // The user kept typing while this save was in flight, so their text
        // derives from what they had typed, not from the body written.
        if (sent.localContent !== undefined && sent.sentContent !== sent.localContent) {
          contentRebase = {
            from: sent.localContent,
            merged: entity.content,
            token: versions.content,
          }
        } else {
          contentBase = { value: entity.content, token: versions.content }
          contentRebase = null
        }
      } else if (sent?.absorbedContent && sent.localContent !== undefined) {
        // Their body already held this save's edit, and the user kept
        // typing: rebase onto their body, as after a merged write.
        contentRebase = {
          from: sent.localContent,
          merged: sent.absorbedContent.value,
          token: sent.absorbedContent.token,
        }
      }
    }
    if (
      sent?.written.content &&
      !sent.conflicts.content &&
      entity.content !== undefined &&
      sent.sentContent !== undefined
    ) {
      opts.onContentSaved?.(entity.content, versions?.content, sent.sentContent)
    }
    // The form never takes relations from a response, so the base moves
    // only when this response answers an unmerged relations save: then the
    // form's lists are exactly what the server stores.
    if (sent?.written.relations && !sent.mergedRelations && versions && entity.relations) {
      relationsBase = { value: { ...entity.relations }, token: versions.relations }
    }
  }

  // Drop a not-yet-sent write for `property` WITHOUT touching form state.
  //
  // `revertField` also restores `lastSeenServer` into the form, which is the
  // wrong baseline when the caller already knows the exact value to restore
  // (it can be older than an intermediate edit the user accepted). Callers
  // that own the restore need only the cancellation half. Returns true if a
  // pending write was dropped; false means it had already fired and the caller
  // must re-save.
  //
  // Currently exercised only by tests: its consumer was the interactive
  // clear-confirm path, deferred to the propose/commit refactor (BUG-FB0LN8).
  // Kept because "cancel a staged write without side effects" is the primitive
  // that refactor needs, and it is cheap and covered.
  function cancelPendingField(property: string): boolean {
    let cancelled = false
    if (timers[property]) {
      clearTimeout(timers[property])
      delete timers[property]
      cancelled = true
    }
    if (property in pending) {
      delete pending[property]
      pendingCount.value = Math.max(0, pendingCount.value - 1)
      cancelled = true
    }
    return cancelled
  }

  function revertField(property: string) {
    unsavedProps.delete(property)
    if (timers[property]) {
      clearTimeout(timers[property])
      delete timers[property]
    }
    if (property in pending) {
      delete pending[property]
      pendingCount.value = Math.max(0, pendingCount.value - 1)
    }
    if (property in lastSeenServer) {
      opts.applyServerProperty(property, lastSeenServer[property])
    } else {
      opts.applyServerProperty(property, undefined)
    }
    if (fieldErrors.value[property]) {
      const next = { ...fieldErrors.value }
      delete next[property]
      fieldErrors.value = next
    }
    setRowIssues([property], [])
  }

  function dropRowWarnings() {
    const next: Record<string, RowIssue[]> = {}
    for (const [k, issues] of Object.entries(rowIssues.value)) {
      const kept = issues.filter((x) => x.severity !== 'warning')
      if (kept.length) next[k] = kept
    }
    rowIssues.value = next
  }

  function setRowIssues(keys: string[], findings: Parameters<typeof rowIssuesByProperty>[0]) {
    const grouped = rowIssuesByProperty(findings)
    if (!keys.some((k) => rowIssues.value[k] || grouped[k])) return
    const next = { ...rowIssues.value }
    for (const k of keys) {
      if (grouped[k]) next[k] = grouped[k]
      else delete next[k]
    }
    rowIssues.value = next
  }

  function revertContent() {
    contentUnsaved = false
    // The server holds the body this tab wrote last, not the one before it.
    if (contentRebase) {
      lastSeenContent = contentRebase.merged
      contentBase = { value: contentRebase.merged, token: contentRebase.token }
      contentRebase = null
    }
    if (contentTimer) {
      clearTimeout(contentTimer)
      contentTimer = null
    }
    if (pendingContent !== null) {
      pendingContent = null
      pendingCount.value = Math.max(0, pendingCount.value - 1)
    }
    opts.applyServerContent(lastSeenContent, 'reverted')
    contentError.value = null
  }

  // C4: typed CommitResult, timeout owner is the composable, aborts
  // in-flight saves on timeout.
  function commitImmediately(timeoutMs = 10_000): Promise<CommitResult> {
    // Flush per-property timers, content timer, relations timer.
    //
    // fireDue drains every ripe property in one batch, so the FIRST iteration
    // typically consumes them all and the rest no-op on its `!pending[p]`
    // guard. The loop is kept (over a key snapshot, so mutation during
    // iteration is safe) because a property enqueued by a merge callback would
    // otherwise be missed.
    for (const p of Object.keys(timers)) {
      const t = timers[p]
      if (t) clearTimeout(t)
      fireDue(p, true)
    }
    if (contentTimer) {
      clearTimeout(contentTimer)
      contentTimer = null
      fireContent()
    }
    if (relationsTimer || relationsDirty) {
      if (relationsTimer) {
        clearTimeout(relationsTimer)
        relationsTimer = null
      }
      fireRelations()
    }
    return new Promise<CommitResult>((resolve) => {
      const timer = setTimeout(() => {
        // Abort whatever is currently in flight; leave the rest of the
        // chain to die naturally with an aborted error.
        if (currentAbort) {
          currentAbort.abort()
        }
        resolve({ settled: false, error: 'timeout' })
      }, timeoutMs)
      queueTail
        .then(() =>
          // A field whose save did not go through is still unsaved: the
          // navigation guard must ask before it is left behind.
          resolve(
            unsavedProps.size > 0 || contentUnsaved
              ? { settled: true, error: lastError.value ?? t('form.saveFailed') }
              : { settled: true }
          )
        )
        .catch((err: unknown) => {
          resolve({ settled: true, error: getErrorMessage(err, t('form.saveFailed')) })
        })
        .finally(() => clearTimeout(timer))
    })
  }

  // The fields whose value on screen did not reach the server.
  function unsavedFields(): { props: string[]; content: boolean } {
    return { props: [...unsavedProps], content: contentUnsaved }
  }

  return {
    target,
    status: computed(() => status.value),
    lastError: computed(() => lastError.value),
    inFlightCount: computed(() => inFlightCount.value),
    pendingCount: computed(() => pendingCount.value),
    fieldErrors: computed(() => fieldErrors.value),
    fieldWarnings: computed(() => fieldWarnings.value),
    rowIssues: computed(() => rowIssues.value),
    contentError: computed(() => contentError.value),
    contentWarning: computed(() => contentWarning.value),
    relationWarnings: computed(() => relationWarnings.value),
    isDirty,
    isContentDirty,
    isRelationsDirty,
    scheduleFieldSave,
    scheduleUnset,
    scheduleContentSave,
    scheduleRelationsChange,
    commitImmediately,
    revertField,
    cancelPendingField,
    revertContent,
    recordServerSnapshot,
    setContentBase,
    contentBaseIfClean,
    mergeServerResponse,
    unsavedFields,
  }
}

// Extract the HTTP status from a thrown error, when available. Returns
// undefined for non-ApiError rejections (network errors, cancellations,
// programming bugs) — callers should treat undefined as "unknown status,
// not necessarily success." Used to populate AutoSaveErrorInfo.status
// for the host's 401/403 dispatch.
function getErrorStatus(err: unknown): number | undefined {
  return err instanceof ApiError ? err.status : undefined
}

// preconditionConflicts returns the failed fields of a 412 answering a PATCH
// with preconditions, or null for any other error.
function preconditionConflicts(err: unknown): FieldConflicts | null {
  if (!(err instanceof ApiError) || err.status !== 412) return null
  return err.problem?.conflicts ?? null
}

function isInvalidRowOp(err: unknown): boolean {
  return err instanceof ApiError && err.status === 422 && err.problem?.type === INVALID_ROW_OP
}

function withPrunedRows(patch: EntityPatch, fresh: Entity): EntityPatch {
  const rows = Object.fromEntries(
    Object.entries(patch.rows ?? {}).map(([k, ops]) => [k, pruneRowOps(ops, fresh.properties?.[k])])
  )
  return { ...patch, rows }
}

function isEmptyConflicts(c: FieldConflicts): boolean {
  return !Object.keys(c.properties ?? {}).length && !c.content && !c.relations
}

function isEmptyPatch(p: EntityPatch): boolean {
  return (
    !Object.keys(p.properties ?? {}).length &&
    !Object.keys(p.rows ?? {}).length &&
    !(p.properties_unset ?? []).length &&
    p.content === undefined &&
    !p.relations
  )
}

function writtenBy(p: EntityPatch): SendResult['written'] {
  return {
    props: new Set([
      ...Object.keys(p.properties ?? {}),
      ...(p.properties_unset ?? []),
      ...Object.keys(p.rows ?? {}),
    ]),
    content: p.content !== undefined,
    relations: !!p.relations,
  }
}

// Spread concurrent retries apart so two tabs that lost the same race do
// not collide again on the resend.
function backoff(attempt: number, signal: AbortSignal): Promise<void> {
  const ms = 50 * attempt + Math.random() * 100
  return new Promise((resolve, reject) => {
    if (signal.aborted) return reject(signal.reason)
    const timer = setTimeout(resolve, ms)
    signal.addEventListener(
      'abort',
      () => {
        clearTimeout(timer)
        reject(signal.reason)
      },
      { once: true }
    )
  })
}
