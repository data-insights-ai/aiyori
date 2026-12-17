// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Identity's part of the mock server: accounts and sessions, invitations, passkeys, sign-on and API keys.
import { apiKeyHandlers, serviceAccountHandlers } from './apiKeys';
import { identityHandlers, mockMe, resetIdentityMock } from './identity';
import { invitationHandlers } from './invitations';
import { oauthHandlers, resetOAuthMock } from './oauth';
import { passkeyHandlers, resetPasskeyMock } from './passkeys';
import { signOnHandlers } from './signOn';
import { userHandlers } from './users';

export const handlers = [
  ...identityHandlers,
  ...userHandlers,
  ...invitationHandlers,
  ...signOnHandlers,
  ...apiKeyHandlers,
  ...serviceAccountHandlers(mockMe),
  ...passkeyHandlers,
  ...oauthHandlers(mockMe),
];

/** Resets the state after each test. */
export function reset() {
  resetIdentityMock();
  resetPasskeyMock();
  resetOAuthMock();
}
