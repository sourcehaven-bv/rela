import { describe, it, expect } from 'vitest'
import {
  AxiosError,
  AxiosHeaders,
  type AxiosResponse,
  type InternalAxiosRequestConfig,
} from 'axios'
import {
  ApiError,
  normalizeApiError,
  toApiError,
  getErrorMessage,
  getScriptError,
  refusedSearchReason,
  shouldDropHeldContent,
  type ProblemDetail,
} from './errors'
import type { ScriptError } from '@/types/scriptError'
import { resetLanguageState } from '@/i18n/locale'

function axiosErrorWith(data: unknown, status = 422, code?: string): AxiosError {
  const config: InternalAxiosRequestConfig = { headers: new AxiosHeaders() }
  const response: AxiosResponse | undefined =
    data === undefined
      ? undefined
      : { data, status, statusText: '', headers: new AxiosHeaders(), config }
  return new AxiosError(`Request failed with status code ${status}`, code, config, {}, response)
}

const problem: ProblemDetail = {
  type: 'about:blank',
  title: 'Validation failed',
  status: 422,
  detail: "relation 'blocks' rejects type 'concept'",
  errors: [{ field: 'status', message: 'unknown value' }],
}

const scriptEnvelope: ScriptError = {
  error: 'script_error',
  correlation_id: 'abc-123',
  script: { surface: 'action', path: 'scripts/x.lua' },
  lua: { message: 'attempt to index a nil value' },
}

// These tests pin the boundary contract (BUG-X9VNE1 why4): what a catch
// site receives for each failure class of the shared client.
describe('normalizeApiError', () => {
  it('wraps a ProblemDetail response with the server message', () => {
    const err = normalizeApiError(axiosErrorWith(problem))
    expect(err).toBeInstanceOf(ApiError)
    expect(err.kind).toBe('http')
    expect(err.status).toBe(422)
    expect(err.message).toBe("relation 'blocks' rejects type 'concept'")
    expect(err.problem).toEqual(problem)
    expect(err.validationErrors).toEqual([{ field: 'status', message: 'unknown value' }])
  })

  it('reads an ACL or affordance 403 as a problem document', () => {
    const problem = {
      type: 'https://rela.dev/errors/forbidden',
      title: 'Forbidden',
      status: 403,
      detail: 'field "kind" is not writable',
      rule_kind: 'affordance',
      rule_id: 'field-affordance:read-only:kind',
    }
    const err = normalizeApiError(axiosErrorWith(problem, 403))
    expect(err.status).toBe(403)
    expect(err.code).toBe('forbidden')
    expect(err.message).toBe('field "kind" is not writable')
    expect(err.problem?.rule_id).toBe('field-affordance:read-only:kind')
  })

  it('explains a same-origin refusal instead of "Request failed (403)"', () => {
    const err = normalizeApiError(
      axiosErrorWith({ error: 'forbidden', reason: 'origin_not_allowed' }, 403)
    )
    expect(err.status).toBe(403)
    expect(err.code).toBe('origin_not_allowed')
    expect(err.message).toBe(
      'This page was opened at an address this server does not accept. Open it at its usual address.'
    )
    expect(
      normalizeApiError(axiosErrorWith({ error: 'forbidden', reason: 'origin_missing' }, 403)).code
    ).toBe('origin_missing')
  })

  it('falls back to title when detail is absent', () => {
    const err = normalizeApiError(axiosErrorWith({ ...problem, detail: undefined }))
    expect(err.message).toBe('Validation failed')
  })

  it('wraps a script_error envelope and keeps it extractable', () => {
    const err = normalizeApiError(axiosErrorWith(scriptEnvelope))
    expect(err.kind).toBe('script')
    expect(err.message).toBe('attempt to index a nil value')
    expect(err.scriptError).toEqual(scriptEnvelope)
    expect(err.correlationId).toBe('abc-123')
  })

  it.each(['ERR_CANCELED', 'ECONNABORTED'])('maps code %s to kind cancelled', (code) => {
    const err = normalizeApiError(axiosErrorWith(undefined, 0, code))
    expect(err.kind).toBe('cancelled')
  })

  it.each(['AbortError', 'CanceledError'])('maps name %s to kind cancelled', (name) => {
    const axiosErr = axiosErrorWith(undefined)
    axiosErr.name = name
    expect(normalizeApiError(axiosErr).kind).toBe('cancelled')
  })

  it('extracts correlation_id from a ProblemDetail body', () => {
    const err = normalizeApiError(axiosErrorWith({ ...problem, correlation_id: 'corr-9' }))
    expect(err.kind).toBe('http')
    expect(err.correlationId).toBe('corr-9')
  })

  it('falls back to the response status when the ProblemDetail omits its own', () => {
    const err = normalizeApiError(axiosErrorWith({ ...problem, status: undefined }, 403))
    expect(err.status).toBe(403)
  })

  it('maps a missing response to kind network', () => {
    const err = normalizeApiError(axiosErrorWith(undefined))
    expect(err.kind).toBe('network')
    expect(err.message).toContain('Network error')
  })

  it('handles an unstructured error body', () => {
    const err = normalizeApiError(axiosErrorWith('<html>bad gateway</html>', 502))
    expect(err.kind).toBe('http')
    expect(err.status).toBe(502)
    expect(err.message).toBe('Request failed (502)')
    expect(err.validationErrors).toEqual([])
  })
})

describe('toApiError', () => {
  it('passes ApiError and non-axios errors through unchanged', () => {
    const already = new ApiError('x', { kind: 'http', original: null })
    expect(toApiError(already)).toBe(already)
    const plain = new TypeError('boom')
    expect(toApiError(plain)).toBe(plain)
  })

  it('normalizes axios errors', () => {
    expect(toApiError(axiosErrorWith(problem))).toBeInstanceOf(ApiError)
  })
})

describe('getErrorMessage', () => {
  it.each<[unknown, string]>([
    [normalizeApiError(axiosErrorWith(problem)), "relation 'blocks' rejects type 'concept'"],
    [new Error('plain failure'), 'plain failure'],
    ['string error', 'string error'],
    [undefined, 'fallback'],
    [{ random: 'object' }, 'fallback'],
    [new Error(''), 'fallback'],
  ])('extracts the best message (%#)', (input, expected) => {
    expect(getErrorMessage(input, 'fallback')).toBe(expected)
  })
})

// rela's writeV1Error passes a JSON POINTER in `detail` to name the field a
// refusal is about, putting the sentence in `title`. Preferring `detail`
// unconditionally rendered a toast reading just "/world".
it('shows the title when detail is a JSON pointer, not the pointer', () => {
  const err = normalizeApiError({
    isAxiosError: true,
    response: {
      status: 422,
      data: {
        type: 'https://rela.dev/errors/validation_failed',
        title: 'world "default" declares no `create:` face',
        detail: '/world',
        status: 422,
      },
    },
  } as never)
  expect(err.message).toBe('world "default" declares no `create:` face')
  expect(err.message).not.toBe('/world')
})

describe('getScriptError', () => {
  it('unwraps the envelope from a normalized ApiError', () => {
    const err = normalizeApiError(axiosErrorWith(scriptEnvelope))
    expect(getScriptError(err)).toEqual(scriptEnvelope)
  })

  it('accepts a bare envelope', () => {
    expect(getScriptError(scriptEnvelope)).toEqual(scriptEnvelope)
  })

  it('returns null for everything else', () => {
    expect(getScriptError(normalizeApiError(axiosErrorWith(problem)))).toBeNull()
    expect(getScriptError(new Error('x'))).toBeNull()
    expect(getScriptError(null)).toBeNull()
  })
})

// Issue #1603 / CONTROL-8-03. A view that holds fetched content on screen
// across a refetch needs to tell "the request failed" from "you may not read
// this any more" — only the second obliges it to drop what is painted.
describe('shouldDropHeldContent', () => {
  // normalizeApiError prefers the ProblemDetail's own `status` over the HTTP
  // one, so the body has to carry the status under test — a fixture pinned at
  // 422 would make every case look like a validation failure.
  function problemAt(status: number): AxiosError {
    return axiosErrorWith({ ...problem, status }, status)
  }

  it.each([
    ['401 expired session', 401],
    ['403 refused capability', 403],
    ['404 read gate (uniform not-found)', 404],
  ])('is true for %s', (_name, status) => {
    expect(shouldDropHeldContent(normalizeApiError(problemAt(status)))).toBe(true)
  })

  it.each([
    ['400 bad request', 400],
    ['422 validation', 422],
    ['500 server error', 500],
    ['503 unavailable', 503],
  ])("is false for %s — the content is still the principal's to see", (_name, status) => {
    expect(shouldDropHeldContent(normalizeApiError(problemAt(status)))).toBe(false)
  })

  it('is false for a network failure, which carries no status', () => {
    expect(shouldDropHeldContent(normalizeApiError(axiosErrorWith(undefined)))).toBe(false)
  })

  it('is false for a cancellation', () => {
    expect(
      shouldDropHeldContent(normalizeApiError(axiosErrorWith(undefined, 0, 'ERR_CANCELED')))
    ).toBe(false)
  })

  it('is false for a non-ApiError rejection', () => {
    expect(shouldDropHeldContent(new Error('boom'))).toBe(false)
    expect(shouldDropHeldContent(null)).toBe(false)
    expect(shouldDropHeldContent({ status: 403 })).toBe(false)
  })

  // Defensive, not observed: writeV1ScriptError hardcodes 422, so the server
  // cannot currently emit a script envelope at 403. The case pins that the
  // classifier reads `status` rather than `kind`, so a future path that does
  // refuse mid-script is classified by the refusal, not the envelope.
  it('is true for a script failure carrying a denial status', () => {
    expect(shouldDropHeldContent(normalizeApiError(axiosErrorWith(scriptEnvelope, 403)))).toBe(true)
  })
})

describe('getErrorMessage in the interface language (TKT-ZL1QAO)', () => {
  const notFound = () =>
    normalizeApiError(
      axiosErrorWith(
        { type: 'https://rela.dev/errors/not_found', title: 'Entity TKT-1 not found', status: 404 },
        404
      )
    )
  const unknownCode = () =>
    normalizeApiError(
      axiosErrorWith(
        {
          type: 'https://rela.dev/errors/cardinality_exceeded',
          title: 'Too many targets',
          status: 422,
        },
        422
      )
    )

  it('reads the code from the problem type', () => {
    expect(notFound().code).toBe('not_found')
    expect(
      normalizeApiError(axiosErrorWith({ type: 'about:blank', title: 'x', status: 400 }, 400)).code
    ).toBeUndefined()
  })

  it('keeps the server message under English, where it is more specific', () => {
    resetLanguageState({ user: 'en' })
    expect(getErrorMessage(notFound())).toBe('Entity TKT-1 not found')
  })

  it('translates a known code under Dutch', () => {
    resetLanguageState({ user: 'nl' })
    expect(getErrorMessage(notFound())).toBe('Niet gevonden')
  })

  it('translates a same-origin refusal under Dutch', () => {
    resetLanguageState({ user: 'nl' })
    const err = normalizeApiError(
      axiosErrorWith({ error: 'forbidden', reason: 'origin_not_allowed' }, 403)
    )
    expect(getErrorMessage(err)).toBe(
      'Deze pagina is geopend via een adres dat deze server niet accepteert. Open de pagina via het gebruikelijke adres.'
    )
  })

  it('falls back to the server message for an unknown code', () => {
    resetLanguageState({ user: 'nl' })
    expect(getErrorMessage(unknownCode())).toBe('Too many targets')
  })

  it('translates network failures and the generic fallback', () => {
    resetLanguageState({ user: 'nl' })
    expect(getErrorMessage(normalizeApiError(axiosErrorWith(undefined)))).toBe(
      'Netwerkfout: de server is niet bereikbaar'
    )
    expect(getErrorMessage(null)).toBe('Er ging iets mis')
    expect(getErrorMessage(null, 'Eigen tekst')).toBe('Eigen tekst')
  })

  it("never replaces a script author's message", () => {
    resetLanguageState({ user: 'nl' })
    expect(getErrorMessage(normalizeApiError(axiosErrorWith(scriptEnvelope, 403)))).toBe(
      normalizeApiError(axiosErrorWith(scriptEnvelope, 403)).message
    )
  })
})

describe('refusedSearchReason', () => {
  const refusal = (code: string) =>
    normalizeApiError(
      axiosErrorWith({ type: `https://rela.dev/errors/${code}`, title: 'No', status: 400, detail: 'too short' }, 400)
    )

  it('gives the reason of a refused search only', () => {
    expect(refusedSearchReason(refusal('invalid_search'))).toBe('too short')
    expect(refusedSearchReason(refusal('invalid_query'))).toBe('')
    expect(refusedSearchReason(new Error('network down'))).toBe('')
  })
})

describe('getErrorMessage keeps server text where a code has no fixed meaning', () => {
  const withCode = (code: string, title: string, status: number) =>
    normalizeApiError(
      axiosErrorWith({ type: `https://rela.dev/errors/${code}`, title, status }, status)
    )

  it.each([
    ['forbidden', 'Missing permission: export', 403],
    ['conflict', 'the target id is already taken', 409],
    ['constructor', 'Odd code', 400],
  ])('%s keeps the server message under Dutch', (code, title, status) => {
    resetLanguageState({ user: 'nl' })
    expect(getErrorMessage(withCode(code as string, title as string, status as number))).toBe(title)
  })
})
