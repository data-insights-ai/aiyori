# 0002 Web app image

## Decision

The web app is the `aiyori-web` image: Caddy serves the static files
and, in Compose, is the public entry and proxy to the api. The Go
binary serves only the API.

- Hashed assets are immutable; `index.html` is not cached.
- One origin: a CDN or ingress routes `/api`, so the session cookie
  stays `SameSite=Strict` without CORS.
- Released separately, the API changes only additively (ADR 0003).

## Alternatives

- **Embedding the web app in the binary**: a UI change needs a backend
  release, and no CDN.
- **nginx**: a second image beside Caddy.
