import type { Query, RequestOptions } from './client'

/** What the pagers need from a client. */
export interface Requester {
  request<T>(method: string, path: string, opts?: RequestOptions): Promise<T>
}

interface PageMeta {
  page?: number
  has_more?: boolean
}

interface PageBody<T> {
  data?: T[]
  meta?: PageMeta
}

interface CursorBody<T> {
  data?: T[]
  entries?: T[]
  next_cursor?: string | null
}

/**
 * Yields every row of a paged list (`/{plural}`, `/_views/...`), page by page.
 *
 * Follows `meta.has_more` and `meta.page`. Stops on an empty page even when
 * `has_more` is set, so a server anomaly cannot loop forever.
 */
export async function* pages<T = unknown>(
  client: Requester,
  path: string,
  query: Query = {},
  signal?: AbortSignal
): AsyncGenerator<T, void, undefined> {
  let page = Number(query.page ?? 1) || 1
  for (;;) {
    const body = await client.request<PageBody<T>>('GET', path, {
      query: { ...query, page },
      signal,
    })
    const rows = body?.data ?? []
    yield* rows
    if (!body?.meta?.has_more || rows.length === 0) return
    page = (body.meta.page ?? page) + 1
  }
}

/**
 * Yields every row of a cursor-paged list (`/_inbox`, mentions).
 *
 * Follows `next_cursor` until it is empty or repeats, and stops on an empty page.
 */
export async function* cursor<T = unknown>(
  client: Requester,
  path: string,
  query: Query = {},
  signal?: AbortSignal
): AsyncGenerator<T, void, undefined> {
  let next: string | undefined = typeof query.cursor === 'string' ? query.cursor : undefined
  for (;;) {
    const body = await client.request<CursorBody<T>>('GET', path, {
      query: { ...query, cursor: next },
      signal,
    })
    const rows = body?.data ?? body?.entries ?? []
    yield* rows
    const prev = next
    next = body?.next_cursor ?? undefined
    if (!next || next === prev || rows.length === 0) return
  }
}
