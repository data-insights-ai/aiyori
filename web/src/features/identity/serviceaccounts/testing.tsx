// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { userEvent } from '@testing-library/user-event';

import { openNewAgent, openRecord } from '../../../test/dialogs';

/** Creates an agent that runs outside from the page shown and opens it. */
export async function createServiceAccount(name: string) {
  const form = await openNewAgent('Outside');
  await userEvent.type(form.getByLabelText('Name of the agent'), name);
  await userEvent.click(form.getByRole('button', { name: 'Create agent' }));
  return openRecord(name);
}
