// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  RouterProvider,
  createBrowserHistory,
  createRootRoute,
  createRouter,
} from '@tanstack/react-router';
import { act, render, screen, waitFor } from '@testing-library/react';
import { useState } from 'react';

import { matchOnly } from '../../test/media';
import { useBackCloses } from './backCloses';

function Sheet({ onClose }: { onClose: () => void }) {
  useBackCloses(onClose);
  return <p>the sheet</p>;
}

function Page() {
  const [open, setOpen] = useState(true);
  return open ? (
    <Sheet
      onClose={() => {
        setOpen(false);
      }}
    />
  ) : (
    <p>the page</p>
  );
}

/** Page at /second, reached from /first (the browser's own history: the
 * memory one never asks a blocker on Back). */
async function atSecond() {
  const start = window.location.href;
  const history = createBrowserHistory();
  onTestFinished(() => {
    history.destroy();
    window.history.pushState(null, '', start);
  });
  const root = createRootRoute({ component: Page, notFoundComponent: () => null });
  const router = createRouter({ history, routeTree: root });
  history.push('/first');
  history.flush();
  history.push('/second');
  history.flush();
  render(<RouterProvider router={router} />);
  await screen.findByText('the sheet');
}

const back = () => {
  act(() => {
    window.history.back();
  });
};

test('Back on a phone closes the sheet first, then leaves the page', async () => {
  matchOnly('(max-width: 720px)');
  await atSecond();
  back();
  expect(await screen.findByText('the page')).toBeInTheDocument();
  await waitFor(() => {
    expect(window.location.pathname).toBe('/second');
  });
  back();
  await waitFor(() => {
    expect(window.location.pathname).toBe('/first');
  });
});

test('Back at a desk leaves the page', async () => {
  await atSecond();
  back();
  await waitFor(() => {
    expect(window.location.pathname).toBe('/first');
  });
});
