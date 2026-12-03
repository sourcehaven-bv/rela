---
id: GUIDE-typescript-client
type: guide
title: "A typed TypeScript client from the OpenAPI spec"
status: published
order: 27
audience: advanced
summary: "Generate TypeScript types from a project's own OpenAPI spec and call rela-server with openapi-fetch"
---

rela-server describes its API in an OpenAPI document at
`/api/v1/_openapi.json`. The document is generated from your `schema.yaml`,
so it names your own entity types and their properties. Two small libraries
turn it into a typed client:

- [openapi-typescript](https://openapi-ts.dev) reads the spec and writes a
  `.d.ts` file with a type for every path, request and response.
- [openapi-fetch](https://openapi-ts.dev/openapi-fetch/) is a thin wrapper
  around `fetch` that checks each call against those types.

The types come from your project, so they match your schema exactly, and you
regenerate them when the schema changes.

rela also has a client package, `@sourcehaven-bv/rela-client`. It adds auth,
typed errors, paging, the event stream and the `_actions` map on top of the
same generated types. See its
[README](https://github.com/sourcehaven-bv/rela/blob/develop/frontend/packages/rela-client/README.md).
This guide uses openapi-fetch directly.

## Generate the types

Install the two packages:

```bash
npm install openapi-fetch
npm install --save-dev openapi-typescript typescript
```

Download the spec from a running server and generate the types. A server
with sign-in needs the same header or token as any other request; see
[Authentication](#authentication).

```bash
curl -s http://localhost:8080/api/v1/_openapi.json -o rela-openapi.json
npx openapi-typescript rela-openapi.json -o src/rela.d.ts
```

Commit both files, or add the two commands to a script in `package.json`
and run it after each schema change. A change to `schema.yaml` changes the
spec, and TypeScript then points at every call that no longer fits.

## Create a client

```ts
import createClient from "openapi-fetch";
import type { paths, components } from "./rela";

export type Problem = components["schemas"]["Error"];

export const rela = createClient<paths>({
  baseUrl: "http://localhost:8080",
});
```

Paths are absolute (`/api/v1/...`), so `baseUrl` is the origin of the
server, or of the proxy in front of it.

## Create, update and list

The examples use a `task` type with a `title` and a `status` enum. Every
type in your schema has the same set of paths under its plural name.

```ts
const created = await rela.POST("/api/v1/tasks", {
  body: { properties: { title: "Write the copy", status: "ready" } },
});
if (created.error) throw new Error(created.error.title);
const id = created.data.id;

const updated = await rela.PATCH("/api/v1/tasks/{id}", {
  params: { path: { id } },
  body: { properties: { status: "done" } },
});
```

TypeScript checks the property names and the enum values. A create
requires the properties your schema marks `required`. A `PATCH` names only
the properties it changes; the server keeps the others. To remove a
property, list its name in `properties_unset`. See
[the PATCH request](data-entry/api-reference.md#the-patch-request) for
relations and content.

The `properties` object of a single-entity response (create, read, update)
is typed, but each property in it is optional. Access rules with `visible:`
can hide a property from a reader, and a hidden property is left out of the
response. List rows are not typed per entity type yet: their `properties`
is a plain object of unknown values.

To list, pass the query parameters. `filter` takes property names and the
values to match:

```ts
const { data, error } = await rela.GET("/api/v1/tasks", {
  params: { query: { per_page: 50, filter: { status: "done" } } },
});
```

## Paging

A list answers with `data` (the rows) and `meta`: `total`, `page`,
`per_page` and `has_more`. Pages start at 1, and `per_page` is at most 100.
Read pages until `has_more` is false:

```ts
async function allDoneTasks() {
  const rows = [];
  for (let page = 1; ; page++) {
    const { data, error } = await rela.GET("/api/v1/tasks", {
      params: { query: { page, per_page: 100, filter: { status: "done" } } },
    });
    if (error) throw new Error(error.title);
    rows.push(...data.data);
    if (!data.meta.has_more) return rows;
  }
}
```

List rows leave out the markdown body. Add `include_content: true` to the
query to get it.

A filter with an operator, such as `filter[status][ne]=done`, is not part of
the typed `filter` object. Write the query string yourself for such a call.
This serializer handles plain values only, so put every filter in it:

```ts
await rela.GET("/api/v1/tasks", {
  params: { query: { per_page: 100 } },
  querySerializer: (query) => {
    const qs = new URLSearchParams();
    for (const [k, v] of Object.entries(query)) qs.set(k, String(v));
    qs.set("filter[status][ne]", "done");
    return qs.toString();
  },
});
```

The operators are `eq`, `ne`, `contains` and `in`. For `in`, repeat the key
`filter[status][in][]` once per value, or give one comma-separated value.

## Errors

openapi-fetch does not throw on an HTTP error. Each call returns either
`data` or `error`, and `response` holds the raw `Response`.

An error body is a problem details object (RFC 9457) with the content type
`application/problem+json`. Its `type` URL is the stable code to branch on;
`title` and `detail` are for people. A validation error lists the fields in
`errors`, each with a `code`, a `path` and a `detail`.

```ts
const res = await rela.GET("/api/v1/tasks/{id}", {
  params: { path: { id: "TASK-999" } },
});
if (res.error) {
  const problem: Problem = res.error;
  if (problem.type === "https://rela.dev/errors/not_found") {
    // The task does not exist, or the caller may not read it.
  }
}
```

A missing entity and an entity the caller may not read give the same 404.

Some problems are not errors. A write that breaks a soft rule, such as an
unknown enum value, is stored and answered with 200 or 201. The response
then carries `warnings`, in the same shape as `errors`. Check it if your
client must not store such values.

## Authentication

How a request proves who sends it depends on how the server is deployed.
[Server security](server-security.md) describes the options.

**Local server without sign-in.** The default server trusts everything on
the machine and needs no sign-in header. rela sends no CORS headers, so a
browser blocks a direct `fetch` from another origin. Serve the app from the
same origin as rela, or proxy `/api` to rela, for example with the Vite dev
server's `server.proxy` option. A proxy keeps the browser's `Origin` header,
so start rela with `--allowed-origin` set to the dev server's origin, for
example `--allowed-origin http://localhost:5173`. Set `changeOrigin: true` on
the proxy so the `Host` header names rela and passes its host check.

**Header from a proxy.** With `--principal-header`, the proxy in front of
rela sets the header. The proxy must strip that header from inbound requests,
because a client could otherwise claim any identity (see the server security
guide). A script therefore authenticates to the proxy, in whatever way the
proxy requires, and the proxy sets the header. The script does not send the
header itself. Sending it directly is only useful for local testing against a
server on loopback with no proxy:

```ts
const rela = createClient<paths>({
  baseUrl: "http://127.0.0.1:8080",
  headers: { "X-User": "alice@example.com" },
});
```

**Signed JWT.** With the `--jwt-*` flags, rela verifies a signed assertion
in the header named by `--jwt-header`. When that is `Authorization`, the
spec declares it as a bearer token. A script sends its token on each
request; middleware can fetch or refresh it first:

```ts
rela.use({
  async onRequest({ request }) {
    request.headers.set("Authorization", `Bearer ${await getToken()}`);
    return request;
  },
});
```

**Session cookie in the browser.** A browser app behind an authenticating
proxy usually holds the proxy's session cookie, and the proxy adds the
assertion for it. On the same origin, `fetch` sends the cookie by itself. rela does not
handle CORS, so serve the app on the same origin as the API. If the app must
run on another origin, the proxy in front of rela has to answer CORS
requests, and that origin must also be allowed with `--allowed-origin`.

The Origin allowlist keeps other websites out. A script that sends no
`Origin`, no `Referer`, no cookie and no `Sec-Fetch-Site` header may skip it
on some paths only, such as the entity and relation paths, `_schema` and
`_events`. Other paths, such as `_search`, need an `Origin` header with an
allowed origin. The full list of paths is in
[Calling the API from scripts](server-security.md#calling-the-api-from-curl-scripts-or-non-browser-clients).

## Keep the types current

The spec changes when `schema.yaml` changes, and only then. Regenerate the
types after every schema change, and run `tsc` in CI so a call that no
longer matches fails the build. To check calls against a test server in
CI, start `rela-server` on a copy of the project and run the client
against it.
