import type { Component } from 'vue'
import type { PropertyDef } from '@/types'
import { isNumericProperty } from '@/types/schema'
import type {
  DenseHintKind,
  WidgetEntry,
  WidgetRegistry,
  WidgetRoutingHint,
  WidgetHintKind,
} from './types'
import TextWidget from './TextWidget.vue'
import TextareaWidget from './TextareaWidget.vue'
import NumberWidget from './NumberWidget.vue'
import CheckboxWidget from './CheckboxWidget.vue'
import DateWidget from './DateWidget.vue'
import DatetimeWidget from './DatetimeWidget.vue'
import SelectWidget from './SelectWidget.vue'
import MultiSelectWidget from './MultiSelectWidget.vue'
import RruleWidget from './RruleWidget.vue'
import FileWidget from './FileWidget.vue'
import FileCellWidget from './FileCellWidget.vue'
import ImageCellWidget from './ImageCellWidget.vue'
import ExternalRefWidget from './ExternalRefWidget.vue'
import RowsWidget from './RowsWidget.vue'
import UrlWidget from './UrlWidget.vue'

// defaultWidgetFor reproduces FieldRenderer's historical dispatch order
// exactly (RR-0Z1P6). Order matters: `list` wins over `values`, which
// wins over scalar type. Changing this order is a behaviour change and a
// separate ticket.
export function defaultWidgetFor(propertyDef?: PropertyDef): string {
  if (propertyDef?.list === true) return 'multi-select'
  if ((propertyDef?.values?.length ?? 0) > 0) return 'select'
  if (propertyDef?.type === 'boolean') return 'checkbox'
  if (propertyDef?.type === 'date') return 'date'
  if (propertyDef?.type === 'datetime') return 'datetime'
  if (isNumericProperty(propertyDef)) return 'number'
  if (propertyDef?.type === 'rrule') return 'rrule'
  if (propertyDef?.type === 'file') return 'file'
  if (propertyDef?.type === 'external_ref') return 'external-ref'
  if (propertyDef?.type === 'rows') return 'rows'
  // The schema admits a link format only on a single-valued string without
  // values, so the list and values rules above never shadow it.
  if (propertyDef?.display?.link === true) return 'url'
  return 'text'
}

// hintKindToWidgetName maps a WidgetRoutingHint kind to the registered
// widget name. View-side callers use this via resolveFromHint instead of
// inventing a synthetic PropertyDef (RR-UD2B).
const hintKindToWidgetName: Record<WidgetHintKind, string> = {
  text: 'text',
  'text-list': 'multi-select',
  enum: 'select',
  'enum-list': 'multi-select',
  boolean: 'checkbox',
  date: 'date',
  datetime: 'datetime',
  integer: 'number',
  rrule: 'rrule',
  url: 'url',
}

// Hint kinds served by a dense-only component. These are NOT registered
// widgets: a registered name is a valid `widget:` override in data-entry.yaml
// and must match the Go validator's table (TKT-3R7RF3). A dense component has
// no edit mode, so it must not be selectable there.
const DENSE_HINT_WIDGETS: Record<Exclude<DenseHintKind, WidgetHintKind>, Component> = {
  file: FileCellWidget,
  image: ImageCellWidget,
}

export function defineWidgetRegistry(): WidgetRegistry {
  const entries = new Map<string, WidgetEntry>()

  function resolveFromHint(hint: WidgetRoutingHint): Component {
    const name = hintKindToWidgetName[hint.kind]
    const entry = entries.get(name) ?? entries.get('text')
    if (!entry) {
      throw new Error('[widget-registry] no widget could be resolved (text widget missing)')
    }
    return entry.component
  }

  return {
    register(name, entry) {
      if (entries.has(name)) {
        console.warn(`[widget-registry] re-registering widget "${name}"`)
      }
      entries.set(name, entry)
    },

    resolve(name, propertyDef) {
      // An explicit widget name wins; falls back to type-based defaulting.
      const requested = name && name.trim() !== '' ? name : undefined
      const resolvedName = requested ?? defaultWidgetFor(propertyDef)

      let entry = entries.get(resolvedName)
      if (!entry) {
        if (requested) {
          console.warn(
            `[widget-registry] unknown widget "${requested}"; falling back to type default`
          )
        }
        entry = entries.get(defaultWidgetFor(propertyDef))
      }
      if (!entry) {
        // text is the universal fallback and is always registered.
        entry = entries.get('text')
      }
      if (!entry) {
        throw new Error('[widget-registry] no widget could be resolved (text widget missing)')
      }

      // The type default picked this widget itself, so there is nothing to
      // warn about. This covers a schema `types:` entry without values,
      // such as a pattern-checked vat_number: its property type is the
      // custom name, which no widget lists, and the text widget is right
      // for it. Warning there logged once per rendered field.
      const chosenByDefault = !requested && entries.get(resolvedName) === entry
      const ptype = propertyDef?.type
      if (
        !chosenByDefault &&
        ptype &&
        entry.supportedPropertyTypes &&
        !entry.supportedPropertyTypes.includes(ptype)
      ) {
        console.warn(
          `[widget-registry] widget "${resolvedName}" does not declare support for property type "${ptype}"`
        )
      }

      return entry.component
    },

    resolveFromHint,

    resolveDense(hint) {
      if (hint.kind === 'file' || hint.kind === 'image') return DENSE_HINT_WIDGETS[hint.kind]
      return resolveFromHint({ kind: hint.kind, propertyName: hint.propertyName })
    },
  }
}

// WIDGET_REGISTRATIONS is the single list buildDefaultRegistry consumes, and
// the one the cross-language drift guard asserts against (TKT-3R7RF3).
//
// It is exported DATA rather than a sequence of register() calls inside the
// builder because a test cannot observe those calls: the registry exposes no
// enumeration, so the guard had to re-declare them — which meant it asserted
// its own copy and stayed green while the real registrations drifted. Keeping
// the list addressable makes the guard structurally unable to miss a change.
export const WIDGET_REGISTRATIONS: ReadonlyArray<{
  name: string
  component: Component
  supportedPropertyTypes: NonNullable<WidgetEntry['supportedPropertyTypes']>
}> = [
  { name: 'text', component: TextWidget, supportedPropertyTypes: ['string'] },
  { name: 'textarea', component: TextareaWidget, supportedPropertyTypes: ['string'] },
  { name: 'number', component: NumberWidget, supportedPropertyTypes: ['integer', 'decimal'] },
  { name: 'checkbox', component: CheckboxWidget, supportedPropertyTypes: ['boolean'] },
  { name: 'date', component: DateWidget, supportedPropertyTypes: ['date'] },
  { name: 'datetime', component: DatetimeWidget, supportedPropertyTypes: ['datetime'] },
  { name: 'select', component: SelectWidget, supportedPropertyTypes: ['enum', 'string'] },
  {
    name: 'multi-select',
    component: MultiSelectWidget,
    supportedPropertyTypes: ['enum', 'string'],
  },
  { name: 'rrule', component: RruleWidget, supportedPropertyTypes: ['rrule'] },
  { name: 'file', component: FileWidget, supportedPropertyTypes: ['file'] },
  {
    name: 'external-ref',
    component: ExternalRefWidget,
    supportedPropertyTypes: ['external_ref'],
  },
  { name: 'rows', component: RowsWidget, supportedPropertyTypes: ['rows'] },
  { name: 'url', component: UrlWidget, supportedPropertyTypes: ['string'] },
]

function buildDefaultRegistry(): WidgetRegistry {
  const r = defineWidgetRegistry()
  for (const { name, component, supportedPropertyTypes } of WIDGET_REGISTRATIONS) {
    r.register(name, { component, supportedPropertyTypes })
  }
  return r
}

export const defaultRegistry: WidgetRegistry = buildDefaultRegistry()
