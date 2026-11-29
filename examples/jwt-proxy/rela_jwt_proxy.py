#!/usr/bin/env python3
"""Minimal identity proxy for rela-server, for local testing and as a reference.

It shows what an identity proxy in front of rela must do:

1. Hold an ES256 (P-256) signing key and publish its public half as a JWKS.
2. Sign a short-lived assertion per request with iss, aud, sub, iat and exp.
3. Drop any assertion header the client sent, then forward the request to rela
   with its own assertion in the X-Auth-Assertion header. Without that step a
   client could pass its own token through.

This proxy does not authenticate anyone: every request is signed as --user,
and while it runs any local process can act as that user. It refuses requests
with a Host other than the listen address, an Origin header, or a
Sec-Fetch-Site of cross-site or same-site. That stops DNS rebinding and most
browser requests, but an old browser without Sec-Fetch-Site can still send a
blind GET (an image or a link) through it. It buffers each response, so
streaming endpoints such as realtime channels do not work through it.
Use it to try rela's JWT mode locally, not in production.

Run rela and the proxy:

    pip install cryptography
    python3 rela_jwt_proxy.py --user alice@example.com &
    rela-server -project . \
        -jwt-issuer http://127.0.0.1:9000 \
        -jwt-audience rela-local \
        -jwt-jwks-url http://127.0.0.1:9000/.well-known/jwks.json

Then call the API through the proxy:

    curl http://127.0.0.1:9000/api/v1/_schema

Start the proxy first: rela-server fetches the JWKS at startup and refuses to
start when it cannot. A plain-http JWKS URL is only accepted on loopback.
"""

import argparse
import base64
import http.client
import http.server
import json
import time
import urllib.parse

from cryptography.hazmat.primitives import hashes
from cryptography.hazmat.primitives.asymmetric import ec
from cryptography.hazmat.primitives.asymmetric.utils import decode_dss_signature

KID = "local-1"
TTL_SECONDS = 300
MAX_BODY = 64 * 1024 * 1024
HOP_BY_HOP = {
    "connection", "keep-alive", "proxy-authenticate", "proxy-authorization",
    "te", "trailers", "transfer-encoding", "upgrade", "host",
}


def b64url(data: bytes) -> str:
    return base64.urlsafe_b64encode(data).rstrip(b"=").decode()


class Signer:
    def __init__(self) -> None:
        self.key = ec.generate_private_key(ec.SECP256R1())

    def jwks(self) -> dict:
        nums = self.key.public_key().public_numbers()
        return {"keys": [{
            "kty": "EC", "crv": "P-256", "alg": "ES256", "use": "sig", "kid": KID,
            "x": b64url(nums.x.to_bytes(32, "big")),
            "y": b64url(nums.y.to_bytes(32, "big")),
        }]}

    def sign(self, claims: dict) -> str:
        header = {"alg": "ES256", "typ": "JWT", "kid": KID}
        signing_input = (
            b64url(json.dumps(header, separators=(",", ":")).encode()) + "." +
            b64url(json.dumps(claims, separators=(",", ":")).encode())
        )
        der = self.key.sign(signing_input.encode(), ec.ECDSA(hashes.SHA256()))
        r, s = decode_dss_signature(der)
        return signing_input + "." + b64url(r.to_bytes(32, "big") + s.to_bytes(32, "big"))


def make_handler(args: argparse.Namespace, signer: Signer, issuer: str):
    upstream = urllib.parse.urlsplit(args.upstream)
    port = args.listen.rsplit(":", 1)[1]
    allowed_hosts = {f"127.0.0.1:{port}", f"localhost:{port}"}

    class Handler(http.server.BaseHTTPRequestHandler):
        def _proxy(self) -> None:
            if self.path == "/.well-known/jwks.json":
                body = json.dumps(signer.jwks()).encode()
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)
                return

            cross_site = (self.headers.get("Sec-Fetch-Site") or "").lower() in ("cross-site", "same-site")
            if self.headers.get("Host") not in allowed_hosts or self.headers.get("Origin") or cross_site:
                self.send_error(403, "requests must come from a local client, not a web page")
                return

            now = int(time.time())
            claims = {"iss": issuer, "aud": args.audience, "sub": args.user,
                      "iat": now, "exp": now + TTL_SECONDS}
            if args.email:
                claims["email"] = args.email

            if "chunked" in (self.headers.get("Transfer-Encoding") or "").lower():
                self.send_error(411, "chunked request bodies are not supported; send Content-Length")
                return
            try:
                length = int(self.headers.get("Content-Length") or 0)
            except ValueError:
                length = -1
            if length < 0 or length > MAX_BODY:
                self.send_error(400, "invalid Content-Length")
                return
            body = self.rfile.read(length) if length else None
            drop = HOP_BY_HOP | {args.header.lower()}
            headers = {k: v for k, v in self.headers.items() if k.lower() not in drop}
            headers[args.header] = signer.sign(claims)

            conn = http.client.HTTPConnection(upstream.hostname, upstream.port or 80, timeout=60)
            try:
                conn.request(self.command, self.path, body=body, headers=headers)
                resp = conn.getresponse()
                data = resp.read()
            except (OSError, http.client.HTTPException) as err:
                self.send_error(502, f"upstream failed: {err}")
                return
            finally:
                conn.close()
            self.send_response(resp.status, resp.reason)
            for k, v in resp.getheaders():
                if "\r" in k + v or "\n" in k + v:
                    continue
                if k.lower() not in HOP_BY_HOP and k.lower() != "content-length":
                    self.send_header(k, v)
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)

        do_GET = do_POST = do_PUT = do_PATCH = do_DELETE = do_HEAD = do_OPTIONS = _proxy

    return Handler


def main() -> None:
    p = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    p.add_argument("--user", required=True, help="the sub claim every request is signed as")
    p.add_argument("--email", help="optional email claim")
    p.add_argument("--listen", default="127.0.0.1:9000")
    p.add_argument("--upstream", default="http://127.0.0.1:8080", help="rela-server address")
    p.add_argument("--audience", default="rela-local", help="must match -jwt-audience")
    p.add_argument("--header", default="X-Auth-Assertion", help="must match -jwt-header")
    args = p.parse_args()

    host, port = args.listen.rsplit(":", 1)
    if host not in ("127.0.0.1", "localhost"):
        p.error("--listen must be a loopback address; rela accepts a plain-http JWKS URL only on loopback")
    if urllib.parse.urlsplit(args.upstream).scheme != "http":
        p.error("--upstream must be an http:// URL")
    issuer = f"http://{host}:{port}"
    server = http.server.ThreadingHTTPServer((host, int(port)), make_handler(args, Signer(), issuer))
    print(f"issuer {issuer}, jwks {issuer}/.well-known/jwks.json, forwarding to {args.upstream}")
    server.serve_forever()


if __name__ == "__main__":
    main()
