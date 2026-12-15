import { ApiError } from '@/api/errors'

export const REFUSED_SEARCH_REASON = 'a word that starts with * or ? needs 3 characters in a row'

/** The failure of a search whose text rela refuses. */
export function refusedSearch(): ApiError {
  return new ApiError(REFUSED_SEARCH_REASON, {
    kind: 'http',
    status: 400,
    problem: {
      type: 'https://rela.dev/errors/invalid_search',
      title: 'Invalid search text',
      status: 400,
      detail: REFUSED_SEARCH_REASON,
    },
    original: null,
  })
}
