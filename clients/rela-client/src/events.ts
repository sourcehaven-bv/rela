import type { RequestOptions } from './client'

/** What the event stream needs from a client. */
export interface Streamer {
  raw(method: string, path: string, opts?: RequestOptions): Promise<Response>
  request<T>(method: string, path: string, opts?: RequestOptions): Promise<T>
}
import { RelaError } from './errors'

/** One server-sent event from `/api/v1/_events`. */
export interface RelaEvent {
  event: string
  data: string
  id?: string
}

export interface EventsOptions {
  /** Resume after this event id. */
  lastEventId?: string
  signal?: AbortSignal
  /** Upper bound on the reconnect delay in ms. Default 30000. */
  maxBackoffMs?: number
  /** Reconnect when no bytes arrive for this long, in ms. Default 90000. */
  idleTimeoutMs?: number
}

/**
 * Parses an SSE byte stream into events.
 *
 * Handles frames split across chunks, multi-line `data:`, comments and CRLF.
 */
export async function* parseSSE(stream: ReadableStream<Uint8Array>): AsyncGenerator<RelaEvent> {
  const reader = stream
    .pipeThrough(new TextDecoderStream() as unknown as ReadableWritablePair<string, Uint8Array>)
    .getReader()
  let buf = ''
  let event = ''
  let data: string[] = []
  let id: string | undefined
  try {
    for (;;) {
      const { value, done } = await reader.read()
      if (done) return
      buf += value
      let start = 0
      const eol = /\r\n|\r|\n/g
      for (;;) {
        eol.lastIndex = start
        const m = eol.exec(buf)
        if (!m) break
        if (m[0] === '\r' && m.index + 1 === buf.length) break
        const line = buf.slice(start, m.index)
        start = m.index + m[0].length
        if (line === '') {
          if (data.length > 0) yield { event: event || 'message', data: data.join('\n'), id }
          event = ''
          data = []
          continue
        }
        if (line.startsWith(':')) continue
        const colon = line.indexOf(':')
        const field = colon < 0 ? line : line.slice(0, colon)
        const val = colon < 0 ? '' : line.slice(colon + 1).replace(/^ /, '')
        if (field === 'event') event = val
        else if (field === 'data') data.push(val)
        else if (field === 'id') id = val
      }
      buf = buf.slice(start)
    }
  } finally {
    reader.releaseLock()
  }
}

function wait(ms: number, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve) => {
    const t = setTimeout(resolve, ms)
    signal?.addEventListener(
      'abort',
      () => {
        clearTimeout(t)
        resolve()
      },
      { once: true }
    )
  })
}

/** Whether a refused stream request is final rather than worth retrying. */
function isFinal(status: number): boolean {
  return status >= 400 && status < 500 && status !== 408 && status !== 429
}

/**
 * Streams events from `/api/v1/_events`, reconnecting until `signal` aborts.
 *
 * Uses fetch, not EventSource, so the auth header is sent and no token goes
 * in the URL. On a drop or an idle timeout it waits with capped, jittered
 * exponential backoff and resumes with `last_event_id`. A 4xx other than 408
 * or 429 ends the stream with that error. The idle timer is paused while the
 * caller handles an event.
 */
export async function* events(
  client: Streamer,
  opts: EventsOptions = {}
): AsyncGenerator<RelaEvent> {
  const maxBackoff = opts.maxBackoffMs ?? 30_000
  const idleMs = opts.idleTimeoutMs ?? 90_000
  let lastId = opts.lastEventId
  let attempt = 0
  while (!opts.signal?.aborted) {
    const ctl = new AbortController()
    const onAbort = () => ctl.abort()
    opts.signal?.addEventListener('abort', onAbort, { once: true })
    let idle: ReturnType<typeof setTimeout> | undefined
    const arm = () => {
      clearTimeout(idle)
      idle = setTimeout(() => ctl.abort(), idleMs)
    }
    try {
      arm()
      const res = await client.raw('GET', '/_events', {
        query: { last_event_id: lastId },
        headers: { Accept: 'text/event-stream' },
        signal: ctl.signal,
      })
      if (!res.ok) {
        await res.body?.cancel().catch(() => undefined)
        if (isFinal(res.status))
          throw new RelaError(`event stream refused: HTTP ${res.status}`, res.status)
      } else if (res.body) {
        for await (const ev of parseSSE(res.body)) {
          clearTimeout(idle)
          attempt = 0
          if (ev.id !== undefined) lastId = ev.id
          yield ev
          arm()
        }
      }
    } catch (err) {
      if (err instanceof RelaError) throw err
    } finally {
      clearTimeout(idle)
      opts.signal?.removeEventListener('abort', onAbort)
      ctl.abort()
    }
    if (opts.signal?.aborted) return
    const delay = Math.min(maxBackoff, 500 * 2 ** attempt) * (0.5 + Math.random() / 2)
    attempt++
    await wait(delay, opts.signal)
  }
}

/** Replaces the live-view subscriptions of event connection `conn`. */
export async function subscribe(
  client: Streamer,
  conn: string,
  subscriptions: { key: string; path: string }[]
): Promise<void> {
  await client.request('PUT', `/_events/${encodeURIComponent(conn)}/subscriptions`, {
    body: { subscriptions },
  })
}
