// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { userEvent } from '@testing-library/user-event';

import { openNew, openRecord } from '../../../test/dialogs';

/** Creates a service account from the page shown and opens it. */
export async function createServiceAccount(name: string) {
  const form = await openNew('New service account');
  await userEvent.type(form.getByLabelText('Name of the service account'), name);
  await userEvent.click(form.getByRole('button', { name: 'Create service account' }));
  return openRecord(name);
}
