// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Toasts } from '@data-insights-ai/ui';
import { QueryClientProvider, useMutation } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { Declined, ProblemError, Unreachable } from '../api/problem';
import { ErrorText } from '../ui/ErrorText';
import { quietChange } from '../ui/failedChanges';
import { createQueryClient } from './queryClient';

const wrong = 'Something went wrong. Please try again.';

/** A page with a button whose change fails with `error`. */
function Failing({ error, says, quiet }: { error: Error; says?: boolean; quiet?: boolean }) {
  const change = useMutation({
    mutationFn: () => Promise.reject(error),
    ...(quiet ? { meta: quietChange } : {}),
  });
  return (
    <>
      <button
        onClick={() => {
          change.mutate();
        }}
      >
        Change
      </button>
      {says && <ErrorText error={change.error} />}
      {change.isError && <p>failed</p>}
    </>
  );
}

async function fail(props: Parameters<typeof Failing>[0]) {
  render(
    <QueryClientProvider client={createQueryClient()}>
      <Failing {...props} />
      <Toasts dismissLabel="Dismiss" />
    </QueryClientProvider>,
  );
  await userEvent.click(screen.getByRole('button', { name: 'Change' }));
  await screen.findByText('failed');
  // The toast's turn, after the page's: two timeouts of the app's.
  for (let i = 0; i < 3; i++) await new Promise((resolve) => setTimeout(resolve));
}

test('a change that fails without a word on the page is said by a toast', async () => {
  await fail({ error: new ProblemError(500, 'broken') });
  await waitFor(() => {
    expect(screen.getByText(wrong)).toBeInTheDocument();
  });
});

test('the toast names a refusal and a server away as the page would', async () => {
  await fail({ error: new ProblemError(403, 'no') });
  expect(await screen.findByText('You are not allowed to do this.')).toBeInTheDocument();
  cleanup();
  await fail({ error: new Unreachable(undefined) });
  expect(await screen.findByText(/cannot reach the server/)).toBeInTheDocument();
});

test('an error the page says is not said twice', async () => {
  await fail({ error: new ProblemError(500, 'broken'), says: true });
  expect(screen.getAllByText(wrong)).toHaveLength(1);
});

test('nothing is said of a change the app made by itself, or the person declined', async () => {
  await fail({ error: new ProblemError(500, 'broken'), quiet: true });
  expect(screen.queryByText(wrong)).not.toBeInTheDocument();
  cleanup();
  await fail({ error: new Declined() });
  expect(screen.queryByText(wrong)).not.toBeInTheDocument();
});
