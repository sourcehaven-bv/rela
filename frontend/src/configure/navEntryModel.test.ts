import { describe, expect, it } from 'vitest'
import { navEntryModel } from './models'
import { newMap } from './tree'

describe('navEntryModel', () => {
  it('reads an analysis entry as the Analysis kind', () => {
    const model = navEntryModel(newMap({ label: 'Checks', analysis: true }), 0, [])
    expect(model).toMatchObject({ label: 'Checks', kind: 'Analysis', kindKey: 'analysis', icon: 'warning' })
  })

  it('names an unlabelled analysis entry after its kind', () => {
    expect(navEntryModel(newMap({ analysis: true }), 0, []).label).toBe('Analysis')
  })
})
