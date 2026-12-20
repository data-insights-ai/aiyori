// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The release the server runs against the one this page was built as:
// whether the page is behind, whether it can still work with the server,
// and what a required reload already tried.
import { queryOptions } from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail } from '../../api/problem';

/** The release this page was built as: `make web-build` passes the tag
 * the server is built with; a local build is "dev". */
export function loadedRelease(): string {
  return (import.meta.env.VITE_AIYORI_VERSION as string | undefined) ?? 'dev';
}

/** Whether the server runs another release than this page. A local build
 * runs against whatever server is at hand, so it is never outdated. */
export function outdated(server: string, loaded: string): boolean {
  return loaded !== 'dev' && server !== loaded;
}

/** A release's major, minor, patch, pre-release stage and number, or
 * nothing for a version that is no release (dev, mock). A pre-release
 * comes before its release, its betas vX.Y.Z-beta.N (stage 0) before its
 * candidates vX.Y.Z-rc.N (stage 1); the release is stage 2. */
function parts(version: string): [number, number, number, number, number] | undefined {
  const match = /^v?(\d+)\.(\d+)\.(\d+)(?:-(beta|rc)\.(\d+))?(?:[-+].*)?$/.exec(version);
  if (!match) return undefined;
  const stage = match[4] === undefined ? 2 : match[4] === 'beta' ? 0 : 1;
  const number = match[5] === undefined ? 0 : Number(match[5]);
  return [Number(match[1]), Number(match[2]), Number(match[3]), stage, number];
}

/** Whether the server runs a release this page's code cannot work with,
 * so the reload is required: semver's breaking part differs, in 0.x the
 * minor (0.1.x to 0.2.0), from 1.0 the major. Either way round: a server
 * rolled back to an older minor forces it too. A patch never does, and
 * neither does a version that is no release. */
export function incompatible(server: string, loaded: string): boolean {
  const s = parts(server);
  const l = parts(loaded);
  if (!s || !l) return false;
  return s[0] !== l[0] || (s[0] === 0 && s[1] !== l[1]);
}

/** Whether the server runs an older release than this page: the web was
 * deployed before the API, or the server was rolled back. A reload then
 * finds no build that fits until the server catches up. By semver, so a
 * server on v0.5.0-rc.2 is older than a page of v0.5.0, one on
 * v0.5.0-beta.3 older than a page of v0.5.0-rc.1. */
export function serverOlder(server: string, loaded: string): boolean {
  const s = parts(server);
  const l = parts(loaded);
  if (!s || !l) return false;
  for (const [i, part] of s.entries()) {
    const other = l[i] ?? part;
    if (part !== other) return part < other;
  }
  return false;
}

/** The server's release. A returning connection asks again, although the
 * answer never goes stale on its own. */
export const healthQuery = queryOptions({
  queryKey: ['system', 'health'],
  queryFn: async () => {
    const { data, error, response } = await api.GET('/health');
    if (error) fail(error, response);
    return data.version;
  },
  refetchOnReconnect: 'always',
});

const reloadKey = 'aiyori.requiredReload';

const pair = (server: string, loaded: string) => `${server} ${loaded}`;

/** A required reload for this server and this build is on its way. The
 * page that comes back with the same pair got the same old build: the web
 * image or the worker has not caught up yet (reloadTried). */
export function noteReload(server: string, loaded: string, storage = sessionStorageOrNone()) {
  try {
    storage?.setItem(reloadKey, pair(server, loaded));
  } catch {
    // Without the note the dialog only cannot say that it was tried.
  }
}

/** Whether a required reload for this server and this build was tried. */
export function reloadTried(server: string, loaded: string, storage = sessionStorageOrNone()) {
  try {
    return storage?.getItem(reloadKey) === pair(server, loaded);
  } catch {
    return false;
  }
}

/** The page works with the server: no required reload is pending. */
export function forgetReload(storage = sessionStorageOrNone()) {
  try {
    storage?.removeItem(reloadKey);
  } catch {
    // Nothing noted that could be read either.
  }
}

function sessionStorageOrNone(): Storage | undefined {
  try {
    return sessionStorage;
  } catch {
    return undefined;
  }
}
