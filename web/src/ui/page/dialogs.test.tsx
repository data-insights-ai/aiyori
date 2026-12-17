// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';

import { DangerPanel, RemovePanel } from './dialogs';

// Every danger zone in the app is this panel: one region named "Danger
// zone", a row per action that applies, nothing when none does.

test('the danger zone shows a row per action that applies, each with its button', async () => {
  const left = vi.fn();
  render(
    <DangerPanel
      actions={[
        { title: 'Delete the group', body: 'Mentions reach no one.', onClick: vi.fn() },
        false,
        {
          title: 'Leave the group',
          body: 'Mentions no longer reach you.',
          variant: 'secondary',
          onClick: left,
        },
      ]}
    >
      <p role="alert">It failed</p>
    </DangerPanel>,
  );
  const zone = screen.getByRole('region', { name: 'Danger zone' });
  expect(
    within(zone)
      .getAllByRole('button')
      .map((b) => b.textContent),
  ).toEqual(['Delete the group', 'Leave the group']);
  expect(within(zone).getByText('Mentions no longer reach you.')).toBeInTheDocument();
  expect(within(zone).getByRole('alert')).toHaveTextContent('It failed');
  await userEvent.click(within(zone).getByRole('button', { name: 'Leave the group' }));
  expect(left).toHaveBeenCalledOnce();
});

test('a button can say the action shorter than its row', () => {
  render(
    <DangerPanel
      actions={[
        {
          title: 'Delete the skill',
          body: 'Gone for good.',
          label: 'Delete lint',
          onClick: vi.fn(),
        },
      ]}
    />,
  );
  expect(screen.getByRole('button', { name: 'Delete lint' })).toBeInTheDocument();
  expect(screen.getByText('Delete the skill')).toBeInTheDocument();
});

test("every button of the danger zone is a finger's target on a phone", () => {
  render(
    <DangerPanel
      actions={[
        { title: 'Delete the group', body: 'Gone for good.', onClick: vi.fn() },
        { title: 'Leave', body: 'Out.', variant: 'secondary', pending: true, onClick: vi.fn() },
      ]}
    />,
  );
  const zone = screen.getByRole('region', { name: 'Danger zone' });
  // styles.css makes .danger-action 44 px on a phone (frontend.md, Touch);
  // jsdom applies no stylesheet.
  for (const button of within(zone).getAllByRole('button')) {
    expect(button).toHaveClass('danger-action');
  }
});

test('no danger zone shows when no action applies', () => {
  const { container } = render(<DangerPanel actions={[false, undefined]} />);
  expect(container).toBeEmptyDOMElement();
});

test('a record removed without a confirmation closes once it is gone', async () => {
  const closed = vi.fn();
  render(
    <RemovePanel
      title="Delete the key"
      body="Assistants no longer run on it."
      remove={{
        isPending: false,
        mutate: (_, { onSuccess }) => {
          onSuccess();
        },
      }}
      onRemoved={closed}
    />,
  );
  await userEvent.click(
    within(screen.getByRole('region', { name: 'Danger zone' })).getByRole('button', {
      name: 'Delete the key',
    }),
  );
  expect(closed).toHaveBeenCalledOnce();
});
