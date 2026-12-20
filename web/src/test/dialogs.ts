// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Test helpers for collections: a row opens its record in a side dialog,
// the toolbar's "New …" opens the create dialog.
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

/** Opens the record the first row of that name opens, in place if given,
 * and returns its dialog. It waits for the row: a heading of that name
 * that opens nothing (a catalog's) may show before it. */
export async function openRecord(name: string, place?: HTMLElement) {
  const row = await waitFor(() => {
    const headings = (place ? within(place) : screen).getAllByRole('heading', { name, level: 3 });
    const found = headings.map((h) => within(h).queryByRole('button', { name })).find(Boolean);
    if (!found) throw new Error(`no row ${name}`);
    return found;
  });
  await userEvent.click(row);
  return within(await screen.findByRole('dialog', { name }));
}

/** Presses the toolbar's create action and returns the dialog it opens,
 * named as the action unless title says otherwise. */
export async function openNew(label: string, title = label) {
  await userEvent.click(await screen.findByRole('button', { name: label }));
  return within(await screen.findByRole('dialog', { name: title }));
}

/** Presses "New agent", chooses where it runs and returns the form that
 * opens for that runtime. */
export async function openNewAgent(where: 'In Aiyori' | 'Outside') {
  const chooser = await openNew('New agent');
  await userEvent.click(chooser.getByRole('radio', { name: new RegExp(`^${where}`) }));
  await userEvent.click(chooser.getByRole('button', { name: 'Continue' }));
  await waitFor(() => {
    expect(screen.queryByRole('group', { name: 'Where it runs' })).not.toBeInTheDocument();
  });
  return within(await screen.findByRole('dialog', { name: 'New agent' }));
}
