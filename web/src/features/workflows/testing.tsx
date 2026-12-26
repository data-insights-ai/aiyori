// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The builder on the mocks, for its tests: it opens on a definition, its
// steps' forms are found by their number, and it saves.
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { Link } from '@tanstack/react-router';

import { state as chat } from '../chat/mocks/chatState';
import { type Definition, useStoredWorkflow } from './editor';
import { resetWorkflowsMock, state } from './mocks/workflowState';
import type { Workflow } from './queries';
import { Builder } from './builder';

const general = chat.channels.find((c) => c.name === 'general')?.id ?? '';

/** A stored workflow of #general with this definition. */
export function stored(definition: Definition): Workflow {
  return {
    id: crypto.randomUUID(),
    scope: 'channel',
    channelId: general,
    name: 'Greeting',
    enabled: true,
    version: 1,
    definition,
    autonomy: 'act',
    manageable: true,
    createdAt: '2026-12-14T09:00:00Z',
    updatedAt: '2026-12-14T09:00:00Z',
  };
}

/** The builder of `w`, as its page shows it. */
export const builder = (w: Workflow) =>
  function StoredBuilder() {
    const now = useStoredWorkflow(w.id, true).data;
    return (
      now && (
        <Builder
          channelId={w.channelId ?? ''}
          workflow={now}
          back={<Link to="/" />}
          backLabel="Workflows"
          onSaved={() => undefined}
        />
      )
    );
  };

/** Opens the builder on a workflow with a definition, on a page `render`
 * shows (the chat's renderPage); the trigger's form is the panel's. */
export const editOn =
  (render: (page: ReturnType<typeof builder>) => unknown) => async (definition: Definition) => {
    const w = stored(definition);
    resetWorkflowsMock([w]);
    render(builder(w));
    await screen.findByRole('heading', { name: 'Then' });
    return document.body;
  };

/** Saves the draft and returns the definition the server stored. */
export async function save(dialog: HTMLElement) {
  const before = state.workflows[0]?.version;
  await userEvent.click(within(dialog).getByRole('button', { name: 'Save version' }));
  await waitFor(() => {
    expect(state.workflows[0]?.version).not.toBe(before);
  });
  return state.workflows[0]?.definition;
}

/** The row of the n-th step in the list (of the first list that has one). */
export const row = (page: HTMLElement, n: number) =>
  within(page).getAllByRole('group', { name: new RegExp(`^Step ${String(n)}:`) })[0] as HTMLElement;

/** Selects the n-th step and returns its form, the panel beside the list. */
export function step(page: HTMLElement, n: number): HTMLElement {
  const name = new RegExp(`^Step ${String(n)}:`);
  const open = within(page).queryByRole('region', { name });
  if (open) return open;
  // The row's own button comes before those of the steps it holds.
  fireEvent.click(within(row(page, n)).getAllByRole('button', { name })[0] as HTMLElement);
  return within(page).getByRole('region', { name });
}

/** The trigger of someone who joins. */
export const member = { kind: 'member' };
