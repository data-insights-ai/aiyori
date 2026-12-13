// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

/** Chooses a filter's value in a list's filter bar: its button, named by
 * the filter and what it is set to, opens a menu of choices. */
export async function chooseFilter(label: string, choice: string) {
  await userEvent.click(screen.getByRole('button', { name: new RegExp(`^${label}`) }));
  await userEvent.click(await screen.findByRole('menuitemradio', { name: choice }));
}
