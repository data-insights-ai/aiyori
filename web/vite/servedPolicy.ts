// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The Content-Security-Policy Caddy serves the app with
// (deploy/web/Caddyfile, security_headers), read from there so that
// `vite preview` serves the builds under the same policy: the e2e `pwa`
// and `policy` projects then fail on what the policy refuses (an injected <style>, a
// Trusted Types sink), as e2e/test.ts fails on every reported violation.
import { readFileSync } from 'node:fs';

/** The app's policy as the Caddyfile writes it. */
export function servedPolicy(): string {
  const caddyfile = readFileSync(new URL('../../deploy/web/Caddyfile', import.meta.url), 'utf8');
  const policy = /^\s*\?Content-Security-Policy "([^"]+)"$/m.exec(caddyfile)?.[1];
  if (policy === undefined) throw new Error('deploy/web/Caddyfile names no app policy');
  return policy;
}
