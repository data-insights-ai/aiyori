// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClient, QueryClientProvider, useMutation, useQuery } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { ProblemError, Unreachable } from '../api/problem';
import { ErrorText, failureText } from './ErrorText';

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

// A dropped network, or the proxy's answer while the server restarts, is
// no fault to name as "Something went wrong": the page says the server
// could not be reached. A read runs again by itself once the connection
// is back (status.ts) and offers to try again meanwhile; a change is
// tried again by doing it again, never by itself.
const away = () => new Unreachable(new TypeError('Failed to fetch'));

test('a read that did not reach the server says it tries again, and offers Try again', async () => {
  let calls = 0;
  const read = () => (++calls === 1 ? Promise.reject(away()) : Promise.resolve('Loaded'));
  render(
    <QueryClientProvider client={client()}>
      <Reader read={read} />
    </QueryClientProvider>,
  );
  expect(
    await screen.findByText(
      'Aiyori cannot reach the server. It tries again when the connection is back.',
    ),
  ).toBeVisible();
  expect(screen.queryByText('Something went wrong. Please try again.')).not.toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
  expect(await screen.findByText('Loaded')).toBeInTheDocument();
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
});

test('a change that did not reach the server asks to check the connection and do it again', async () => {
  function Unsent() {
    const m = useMutation({ mutationFn: () => Promise.reject(away()) });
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
  render(
    <QueryClientProvider client={client()}>
      <Unsent />
    </QueryClientProvider>,
  );
  await userEvent.click(screen.getByRole('button', { name: 'Change' }));
  expect(
    await screen.findByText('Aiyori cannot reach the server. Check your connection and try again.'),
  ).toBeVisible();
  expect(screen.queryByRole('button', { name: 'Try again' })).not.toBeInTheDocument();
});

test('the words of a failed change, for a page that shows them itself', () => {
  const t = (key: string) => key;
  expect(failureText(away(), t)).toBe('ui.error.unreachable');
  expect(failureText(new DOMException('late', 'TimeoutError'), t)).toBe('ui.error.timeout');
  expect(failureText(new Error('bug'), t)).toBe('ui.error.unknown');
});
