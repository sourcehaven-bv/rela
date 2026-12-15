// TKT-G7N5 AC9: RelationCards consumes the per-relation-type
// affordance verdict (`:verdict` prop sourced from
// `entity._relations[type]` in DynamicForm). Verifies:
//
//   - `creatable === false` → + Add button absent
//   - `removable === false` → per-link x button absent on every link
//   - `fields[name].writable === false` → inline meta-field input
//     rendered with disabled attribute
//   - default (no verdict / verdict-fields-undefined) → all buttons
//     and inputs visible / enabled

import { describe, it, expect, beforeEach, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import RelationCards from './RelationCards.vue'
import CheckboxWidget from '@/widgets/CheckboxWidget.vue'
import { useSchemaStore } from '@/stores/schema'
import type { FormFieldOrRelation, RelationAffordance, Entity } from '@/types'

// Mock the API layer so we can return canned relations/entities
// without booting the network stack.
vi.mock('@/api', async () => {
  const actual = await vi.importActual<Record<string, unknown>>('@/api')
  return {
    ...actual,
    getEntityRelations: vi.fn(),
    getEntity: vi.fn(),
    searchEntities: vi.fn(),
  }
})

import { getEntityRelations, getEntity, searchEntities } from '@/api'
import { refusedSearch, REFUSED_SEARCH_REASON } from '@/test/refusedSearch'
import { SEARCH_DEBOUNCE_MS } from '@/utils/searchTiming'

function seedSchema() {
  const schemaStore = useSchemaStore()
  schemaStore.entityTypes.set('ticket', {
    name: 'ticket',
    label: 'Ticket',
    properties: {},
  } as never)
  schemaStore.entityTypes.set('feature', {
    name: 'feature',
    label: 'Feature',
    properties: {},
  } as never)
  schemaStore.relationTypes.set('implements', {
    name: 'implements',
    from: ['ticket'],
    to: ['feature'],
    // Add a meta property so the inline-edit input renders.
    properties: { note: { type: 'string' } },
  } as never)
}

function seedRelations(
  targets: string[],
  metaByTarget: Record<string, Record<string, unknown>> = {}
) {
  ;(getEntityRelations as ReturnType<typeof vi.fn>).mockResolvedValue(
    targets.map((id) => ({
      id,
      type: 'feature',
      meta: metaByTarget[id] || {},
    }))
  )
  ;(getEntity as ReturnType<typeof vi.fn>).mockImplementation((_, id: string) =>
    Promise.resolve({
      id,
      type: 'feature',
      properties: { title: id },
    } as Entity)
  )
}

async function mountCards(opts: {
  verdict?: RelationAffordance
  links?: string[]
  extra?: Partial<FormFieldOrRelation>
  relationDescription?: string
}) {
  seedSchema()
  if (opts.relationDescription) {
    const schemaStore = useSchemaStore()
    const rel = schemaStore.relationTypes.get('implements')
    schemaStore.relationTypes.set('implements', {
      ...rel,
      description: opts.relationDescription,
    } as never)
  }
  seedRelations(opts.links ?? ['FEAT-001'])
  const field: FormFieldOrRelation = {
    relation: 'implements',
    label: 'Implements',
    widget: 'cards',
    // Declare meta properties on the field so the inline-edit input
    // renders inside each card. Matches app.yaml usage.
    properties: [{ property: 'note', label: 'Note' }],
    ...opts.extra,
  } as never
  const wrapper = mount(RelationCards, {
    props: {
      field,
      entityType: 'ticket',
      entityId: 'TKT-001',
      verdict: opts.verdict,
    },
    attachTo: document.body,
  })
  await flushPromises()
  return wrapper
}

describe('RelationCards help texts', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
  })

  it('renders the authored help as markdown and the hint behind a button', async () => {
    const wrapper = await mountCards({
      extra: { help: 'Pick the **features**.', hint: 'Long guidance.' },
    })
    expect(wrapper.find('.field-help strong').text()).toBe('features')
    const toggle = wrapper.find('[data-testid="field-hint-toggle"]')
    expect(toggle.attributes('aria-label')).toBe('More information about Implements')
    await toggle.trigger('click')
    expect(wrapper.find('.field-hint').text()).toBe('Long guidance.')
    wrapper.unmount()
  })

  it('falls back to the relation type description without authored help', async () => {
    const wrapper = await mountCards({ relationDescription: 'Features this *ticket* delivers.' })
    expect(wrapper.find('.field-help em').text()).toBe('ticket')
    wrapper.unmount()
  })

  it('prefers the authored help over the relation type description', async () => {
    const wrapper = await mountCards({
      relationDescription: 'Type description.',
      extra: { help: 'Form help.' },
    })
    expect(wrapper.find('.field-help').text()).toBe('Form help.')
    wrapper.unmount()
  })

  it('renders neither without help or hint', async () => {
    const wrapper = await mountCards({})
    expect(wrapper.find('.field-help').exists()).toBe(false)
    expect(wrapper.find('[data-testid="field-hint-toggle"]').exists()).toBe(false)
    wrapper.unmount()
  })
})

describe('RelationCards affordance plumbing', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
  })

  it('default (no verdict): + Add button and per-link x button both visible', async () => {
    const wrapper = await mountCards({})
    expect(wrapper.find('.add-btn').exists()).toBe(true)
    expect(wrapper.find('.remove-btn').exists()).toBe(true)
    wrapper.unmount()
  })

  it('card shows the title and the type label below it, without the entity id', async () => {
    const wrapper = await mountCards({ links: ['FEAT-001'] })
    const identity = wrapper.find('.card-identity')
    expect(identity.text()).not.toContain('FEAT-001-')
    expect(wrapper.find('.entity-id').exists()).toBe(false)
    expect(wrapper.find('.entity-title').text()).toBe('FEAT-001')
    expect(wrapper.find('.entity-type').text()).toBe('Feature')
    const kids = Array.from(identity.element.children).map((c) => (c as HTMLElement).className)
    expect(kids[0]).toContain('entity-title')
    expect(kids[1]).toContain('entity-meta')
    wrapper.unmount()
  })

  it('creatable=false: + Add button absent; remove still visible', async () => {
    const wrapper = await mountCards({
      verdict: { creatable: false },
    })
    expect(wrapper.find('.add-btn').exists()).toBe(false)
    expect(wrapper.find('.remove-btn').exists()).toBe(true)
    wrapper.unmount()
  })

  it('removable=false: per-link x button absent on every link; add still visible', async () => {
    const wrapper = await mountCards({
      verdict: { removable: false },
      links: ['FEAT-001', 'FEAT-002'],
    })
    // No remove button on ANY card.
    expect(wrapper.findAll('.remove-btn').length).toBe(0)
    expect(wrapper.find('.add-btn').exists()).toBe(true)
    wrapper.unmount()
  })

  it('both creatable=false and removable=false: both affordances hidden', async () => {
    const wrapper = await mountCards({
      verdict: { creatable: false, removable: false },
    })
    expect(wrapper.find('.add-btn').exists()).toBe(false)
    expect(wrapper.find('.remove-btn').exists()).toBe(false)
    wrapper.unmount()
  })

  it('fields.<meta>.writable=false: inline meta input rendered with disabled', async () => {
    const wrapper = await mountCards({
      verdict: {
        fields: { note: { writable: false } },
      },
      links: ['FEAT-001'],
    })
    const metaInput = wrapper.find('input.inline-edit')
    expect(metaInput.exists()).toBe(true)
    expect(metaInput.attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })

  it('absent fields entry: meta input enabled (default writable)', async () => {
    const wrapper = await mountCards({
      verdict: { creatable: true }, // verdict present but no fields entry
    })
    const metaInput = wrapper.find('input.inline-edit')
    expect(metaInput.exists()).toBe(true)
    expect(metaInput.attributes('disabled')).toBeUndefined()
    wrapper.unmount()
  })

  // Regression (BUG-1P88YM): the search dropdown must render the backend's
  // metamodel-aware _title, NOT properties.title. For any project whose
  // display_property is not literally "title" (e.g. "naam"),
  // properties.title is empty and the row would otherwise show the bare ID.
  // This fixture deliberately seeds only _title (no `title` property).
  it('search result renders _title, not properties.title', async () => {
    ;(searchEntities as ReturnType<typeof vi.fn>).mockResolvedValue({
      data: [
        {
          id: 'FEAT-DO-1',
          type: 'feature',
          properties: { naam: 'Pseudoniem API' }, // display_property is naam
          _title: 'Pseudoniem API',
        },
      ],
    })
    const wrapper = await mountCards({})

    await wrapper.find('button.add-btn').trigger('click')
    const input = wrapper.find('input.search-input')
    await input.setValue('pseud')
    // The searchQuery watcher debounces SEARCH_DEBOUNCE_MS before calling doSearch.
    await new Promise((r) => setTimeout(r, SEARCH_DEBOUNCE_MS + 50))
    await flushPromises()

    const row = wrapper.find('.search-result .result-title')
    expect(row.exists()).toBe(true)
    expect(row.text()).toBe('Pseudoniem API')
    expect(row.text()).not.toBe('FEAT-DO-1')
    wrapper.unmount()
  })

  it('shows why rela refused the search', async () => {
    ;(searchEntities as ReturnType<typeof vi.fn>).mockRejectedValue(refusedSearch())
    const wrapper = await mountCards({})
    await wrapper.find('button.add-btn').trigger('click')
    await wrapper.find('input.search-input').setValue('*re')
    await new Promise((r) => setTimeout(r, SEARCH_DEBOUNCE_MS + 50))
    await flushPromises()
    expect(wrapper.find('.search-empty').text()).toBe(REFUSED_SEARCH_REASON)
    wrapper.unmount()
  })
})

// An incoming content edge from a faced source belongs to one face, so the
// add search offers one row per face. Which faces it offers is the server's
// `linkable` answer for this relation, never the face's update hint.
describe('RelationCards incoming face picking', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
  })

  function face(faceName: string, linkable: boolean | undefined, update: boolean): Entity {
    return {
      id: 'POL-1',
      type: 'policy',
      properties: {},
      _title: `POL-1 ${faceName}`,
      _self: `/api/v1/policies/POL-1@${faceName}`,
      _actions: { update },
      ...(linkable === undefined ? {} : { linkable }),
    }
  }

  async function searchFaces(rows: Entity[]) {
    const schemaStore = useSchemaStore()
    schemaStore.entityTypes.set('policy', {
      name: 'policy',
      label: 'Policy',
      properties: {},
      faces: { draft: { label: 'Draft' }, published: { label: 'Published' } },
    } as never)
    schemaStore.entityTypes.set('control', {
      name: 'control',
      label: 'Control',
      properties: {},
    } as never)
    schemaStore.relationTypes.set('implements', {
      name: 'implements',
      from: ['policy'],
      to: ['control'],
      scope: 'content',
    } as never)
    ;(getEntityRelations as ReturnType<typeof vi.fn>).mockResolvedValue([])
    ;(searchEntities as ReturnType<typeof vi.fn>).mockResolvedValue({ data: rows })
    const field: FormFieldOrRelation = {
      relation: 'implements',
      label: 'Implemented by',
      widget: 'cards',
      direction: 'incoming',
    } as never
    const wrapper = mount(RelationCards, {
      props: { field, entityType: 'control', entityId: 'CTRL-1' },
      attachTo: document.body,
    })
    await flushPromises()
    await wrapper.find('button.add-btn').trigger('click')
    await wrapper.find('input.search-input').setValue('pol')
    // The searchQuery watcher debounces SEARCH_DEBOUNCE_MS before calling doSearch.
    await new Promise((r) => setTimeout(r, SEARCH_DEBOUNCE_MS + 50))
    await flushPromises()
    return wrapper
  }

  it('asks the search for the relation context', async () => {
    const wrapper = await searchFaces([face('draft', true, true)])
    const calls = (searchEntities as ReturnType<typeof vi.fn>).mock.calls
    expect(calls.length).toBeGreaterThan(0)
    for (const call of calls) {
      expect(call[1].type).toBe('policy')
      expect(call[1].link).toEqual({ relation: 'implements', direction: 'incoming' })
    }
    wrapper.unmount()
  })

  it('offers the linkable faces, whatever the update hint says', async () => {
    const wrapper = await searchFaces([face('draft', true, false), face('published', false, true)])
    const titles = wrapper.findAll('.search-result .result-title').map((r) => r.text())
    expect(titles).toEqual(['POL-1 draft'])
    wrapper.unmount()
  })
})

// TKT-CBSTYLE. Both boolean inputs in RelationCards render the shared
// CheckboxWidget rather than a locally-styled `<input type="checkbox">`.
//
// This file used to hand-roll a duplicate of the widget's CSS
// (`.inline-edit-checkbox`). The copies drifted — the tick was off-centre and
// the focus ring was a hardcoded indigo — and fixing the widget silently left
// this surface broken. These tests pin the consolidation so the duplicate
// cannot come back unnoticed: they assert the WIDGET is mounted, not merely
// that some checkbox exists, which a re-introduced raw input would satisfy.
describe('RelationCards boolean meta fields use the shared CheckboxWidget', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
  })

  async function mountWithBoolean(opts: {
    verdict?: RelationAffordance
    meta?: Record<string, unknown>
  }) {
    const schemaStore = useSchemaStore()
    schemaStore.entityTypes.set('ticket', {
      name: 'ticket',
      label: 'Ticket',
      properties: {},
    } as never)
    schemaStore.entityTypes.set('feature', {
      name: 'feature',
      label: 'Feature',
      properties: {},
    } as never)
    schemaStore.relationTypes.set('implements', {
      name: 'implements',
      from: ['ticket'],
      to: ['feature'],
      properties: { blocking: { type: 'boolean' } },
    } as never)
    seedRelations(['FEAT-001'], { 'FEAT-001': opts.meta ?? {} })
    const field: FormFieldOrRelation = {
      relation: 'implements',
      label: 'Implements',
      widget: 'cards',
      properties: [{ property: 'blocking', label: 'Blocking' }],
    } as never
    const wrapper = mount(RelationCards, {
      props: {
        field,
        entityType: 'ticket',
        entityId: 'TKT-001',
        verdict: opts.verdict,
      },
      attachTo: document.body,
    })
    await flushPromises()
    return wrapper
  }

  it('renders CheckboxWidget for a boolean meta property', async () => {
    const wrapper = await mountWithBoolean({})
    expect(wrapper.findComponent(CheckboxWidget).exists()).toBe(true)
    wrapper.unmount()
  })

  it('reflects the stored boolean value', async () => {
    const wrapper = await mountWithBoolean({ meta: { blocking: true } })
    const cb = wrapper.findComponent(CheckboxWidget)
    expect((cb.find('input').element as HTMLInputElement).checked).toBe(true)
    wrapper.unmount()
  })

  it('a writable=false verdict still disables the boolean field', async () => {
    // The disabled path used to be a plain :disabled attribute on a raw input;
    // it now travels through the widget's prop. Same ACL guarantee either way.
    const wrapper = await mountWithBoolean({
      verdict: { fields: { blocking: { writable: false } } } as never,
    })
    const input = wrapper.findComponent(CheckboxWidget).find('input')
    expect(input.attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })

  it('no locally-styled checkbox class remains in the rendered output', async () => {
    const wrapper = await mountWithBoolean({})
    expect(wrapper.find('.inline-edit-checkbox').exists()).toBe(false)
    wrapper.unmount()
  })
})
