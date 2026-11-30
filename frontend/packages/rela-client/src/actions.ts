import type { Requester } from './paging'

/** An entity or list response's `_actions` map. */
export type ActionsMap = Record<string, boolean>

export interface ActionResult {
  redirect?: string
  message?: string
  message_type?: 'success' | 'info' | 'warning' | 'error'
  [key: string]: unknown
}

/** A detail action the server offers on an entity. */
export interface OfferedAction {
  id: string
  run(input?: Record<string, unknown>): Promise<ActionResult | null>
}

/**
 * Reads the `_actions` map of an entity or list response.
 *
 * `can(verb)` follows the server's rule: a verb renders unless it is false.
 * `offered` lists the `action:<id>` keys, which appear only when true, each
 * with a `run` that posts to `/_action/{id}`. A run names `address`, which
 * defaults to the response's `id`. The map is a hint; the server authorizes
 * every call again.
 */
export function actions(client: Requester, response: object | undefined, address?: string) {
  const r = (response ?? {}) as { _actions?: ActionsMap; id?: unknown }
  const m = r._actions ?? {}
  const target = address ?? (typeof r.id === 'string' ? r.id : undefined)
  return {
    can: (verb: string): boolean => m[verb] !== false,
    offered: Object.keys(m)
      .filter((k) => k.startsWith('action:') && m[k] === true)
      .map<OfferedAction>((k) => {
        const id = k.slice('action:'.length)
        return {
          id,
          run: (input = {}) => {
            if ('entity_id' in input || 'entity_ids' in input) {
              return Promise.reject(
                new TypeError('run() sets the entity; pass an address to actions() instead')
              )
            }
            return client.request<ActionResult | null>(
              'POST',
              `/_action/${encodeURIComponent(id)}`,
              {
                body: { ...input, ...(target ? { entity_ids: [target] } : {}) },
              }
            )
          },
        }
      }),
  }
}
