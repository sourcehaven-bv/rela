import { describe, it, expect } from 'vitest'
import { readonly } from 'vue'
import { mount } from '@vue/test-utils'
import MentionMenu from './MentionMenu.vue'
import { SEARCH_FAILED } from './mentionMenuState'
import type { MentionMenuState } from './useMentionMenu'
import { REFUSED_SEARCH_REASON } from '@/test/refusedSearch'
import { resetLanguageState } from '@/i18n/locale'

function text(errorMsg: string): string {
  const state: MentionMenuState = {
    open: true,
    query: '*re',
    items: [],
    highlightedIndex: 0,
    loading: false,
    errorMsg,
    typeItems: [],
    scopeType: null,
    typesFirst: false,
    starting: false,
    searches: true,
    highlight: null,
    pending: false,
  }
  const wrapper = mount(MentionMenu, { props: { state: readonly(state), highlightedIndex: -1 } })
  const out = wrapper.text()
  wrapper.unmount()
  return out
}

describe('MentionMenu', () => {
  it('shows why rela refused the search, and a translated line otherwise', () => {
    resetLanguageState({ user: 'nl' })
    expect(text(REFUSED_SEARCH_REASON)).toContain(REFUSED_SEARCH_REASON)
    expect(text(SEARCH_FAILED)).toContain('Zoeken mislukt')
    resetLanguageState({ user: 'en' })
  })
})
