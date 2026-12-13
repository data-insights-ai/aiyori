// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { mockHostListed } from '../../workspace/mocks/hosts';

/** Why an outgoing webhook may not call a URL, as the server says it, or
 * undefined when it may: https only, except to a host on the workspace's
 * list of internal hosts, which only a privileged (admin's) webhook may
 * call, over http too. */
export function urlRefusal(raw: string, privileged: boolean): string | undefined {
  let url: URL;
  try {
    url = new URL(raw);
  } catch {
    return 'The URL is not valid.';
  }
  const secure = url.protocol === 'https:';
  if (!secure && url.protocol !== 'http:') return 'The URL must be https.';
  const port = Number(url.port || (secure ? 443 : 80));
  const isListed = mockHostListed(url.hostname.replace(/^\[|\]$/g, '').toLowerCase(), port);
  if (isListed && !privileged)
    return 'Only a webhook an admin set up may call a listed internal host.';
  if (!secure && !isListed) return 'The URL must be https.';
  return undefined;
}
