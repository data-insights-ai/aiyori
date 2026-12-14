// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

/** Whether a bearer token is set after a change, as the server decides it
 * (integrations.ChangeBearer), or the refusal: absent keeps it, empty
 * removes it, a new URL of an integration with a token needs it again,
 * and removing the URL removes it. The mocks keep only whether one is
 * set, never the token. */
export function bearerAfter(
  set: boolean,
  oldUrl: string | undefined,
  newUrl: string | undefined,
  token: string | undefined,
): boolean | { refused: string } {
  if (token === undefined) {
    if (!set || oldUrl === newUrl) return set;
    if (!newUrl) return false;
    return { refused: 'bearerToken: give the token again for the new URL, or empty to remove it' };
  }
  const value = token
    .trim()
    .replace(/^bearer([ \t]+|$)/i, '')
    .trim();
  if (token.length > 4112) return { refused: 'bearerToken: too long' };
  if (value === '' && token !== '') return { refused: 'bearerToken: a token, or "" to remove it' };
  if (value === '') return false;
  if (!newUrl) return { refused: 'bearerToken: only with a URL' };
  if (value.length > 4096 || /[^\x21-\x7e]/.test(value))
    return { refused: 'bearerToken: at most 4096 visible ASCII characters without spaces' };
  return true;
}
