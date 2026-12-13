// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClient, QueryClientProvider, useMutation, useQuery } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { ProblemError } from '../api/problem';
import { ErrorText } from './ErrorText';

function Reader({ read }: { read: () => Promise<string> }) {
  const q = useQuery({ queryKey: ['thing'], queryFn: read });
  return (
    <>
      {q.data && <p>{q.data}</p>}
      <ErrorText error={q.error} />
    </>
  );
}

function Changer() {
  const m = useMutation({ mutationFn: () => Promise.reject(new Error('down')) });
  return (
    <>
      <button
        type="button"
        onClick={() => {
          m.mutate();
        }}
      >
        Change
      </button>
      <ErrorText error={m.error} />
    </>
  );
}

const client = () => new QueryClient({ defaultOptions: { queries: { retry: false } } });

test('a read that failed offers Try again, which reads again', async () => {
  let calls = 0;
  const read = () =>
    ++calls === 1 ? Promise.reject(new Error('down')) : Promise.resolve('Loaded');
  render(
    <QueryClientProvider client={client()}>
      <Reader read={read} />
    </QueryClientProvider>,
  );
  expect(await screen.findByText('Something went wrong. Please try again.')).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
  expect(await screen.findByText('Loaded')).toBeInTheDocument();
  expect(screen.queryByText('Something went wrong. Please try again.')).not.toBeInTheDocument();
});

test('a change that failed is tried again by doing it again: no Try again', async () => {
  render(
    <QueryClientProvider client={client()}>
      <Changer />
    </QueryClientProvider>,
  );
  await userEvent.click(screen.getByRole('button', { name: 'Change' }));
  expect(await screen.findByText('Something went wrong. Please try again.')).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Try again' })).not.toBeInTheDocument();
});

test('a failed API call names its request id in its details, to pass on', async () => {
  render(<ErrorText error={new ProblemError(500, 'Internal Server Error', 'req-42')} />);
  await userEvent.click(screen.getByRole('button', { name: 'Details' }));
  expect(screen.getByRole('alert')).toHaveTextContent('req-42');
  expect(screen.getByRole('button', { name: 'Copy Request ID' })).toBeVisible();
});

test('a read the server did not answer in time says so and offers Try again', async () => {
  let calls = 0;
  const read = () =>
    ++calls === 1
      ? Promise.reject(new DOMException('late', 'TimeoutError'))
      : Promise.resolve('Loaded');
  render(
    <QueryClientProvider client={client()}>
      <Reader read={read} />
    </QueryClientProvider>,
  );
  expect(
    await screen.findByText('The server did not answer in time. Please try again.'),
  ).toBeVisible();
  await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
  expect(await screen.findByText('Loaded')).toBeInTheDocument();
});
