# Run Aiyori locally

You need Go, Node.js 24 with corepack, Docker with Compose and buildx,
and `make`. The stack runs the same containers as a server.

1. Install the dependencies once (the token reads the design system from
   GitHub Packages, CONTRIBUTING.md), then check that the code builds and
   its tests pass:

   ```sh
   NODE_AUTH_TOKEN=$(gh auth token) make setup
   make lint test
   ```

2. Start the stack. This creates the local secrets under
   `deploy/compose/.state/`, builds the three images (api and work,
   PostgreSQL, web) and starts every service:

   ```sh
   make dev-up
   ```

   The first start creates the internal CA and every workload certificate
   (the `certs` service), then PostgreSQL and Redis, then runs the
   migrations, then starts the api and Caddy.

3. Call the API through Caddy:

   ```sh
   make dev-smoke
   ```

   It prints `{"status":"ok","version":"dev"}`. The request went browser →
   Caddy (TLS with Caddy's local CA) → api (mutual TLS with the web
   certificate), and the api is connected to PostgreSQL and Redis with its
   own certificate. It then waits for Prometheus to scrape every target
   once (up to half a minute) and fails if one is down.

4. Trust Caddy's local CA. Browsers refuse passkeys on a page with a
   certificate warning, so the CA must be trusted before you can sign in:

   ```sh
   make dev-ca   # writes deploy/compose/.state/caddy-root.crt
   ```

   On macOS, run this yourself (it asks for your password):
   `sudo security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain deploy/compose/.state/caddy-root.crt`.
   Firefox has its own store: Settings, Certificates, Import. `make
   dev-clean` creates a new CA, which has to be trusted again.

5. Invite yourself as the first admin and open the printed link:

   ```sh
   make dev-invite EMAIL=you@example.org
   ```

   The link (`https://localhost:8443/join#…`) works once, for 24 hours.
   The browser creates a passkey; after that you sign in with it. Further
   people are invited under Administration.

   To work on the web app without the backend, run
   `make dev` and open <http://localhost:5173>.

6. Stop the stack with `make dev-down` (data stays) or `make dev-clean`
   (deletes data, certificates and secrets).
