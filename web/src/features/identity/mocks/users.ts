// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { http } from '../../../mocks/http';
import { keysetPage } from '../../../mocks/keyset';
import { problem } from '../../../mocks/problem';
import { mockAllAccounts } from './identity';

// The administration's list of accounts, apart from the accounts and
// sessions themselves (identity.ts).
export const userHandlers = [
  // As the server: by name, searched by name or address, of one kind.
  http.get('/users', ({ query, response }) => {
    const q = (query.get('q') ?? '').trim().toLowerCase();
    const kind = query.get('kind');
    const role = query.get('role');
    const found = mockAllAccounts().filter(
      (u) =>
        (kind === null || u.kind === kind) &&
        (role === null || u.role === role) &&
        (u.displayName.toLowerCase().includes(q) || (u.email ?? '').toLowerCase().includes(q)),
    );
    const page = keysetPage(found, (u) => u.displayName, query, { list: 'users' });
    return page
      ? response(200).json(page)
      : response('default').json(problem(422), { status: 422 });
  }),
];
