// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { fireEvent, renderHook, waitFor } from '@testing-library/react';

import { server } from '../../../mocks/server';
import { useActivity } from './useActivity';

/** The reports the hook sends, in order. */
function reports() {
  const sent: boolean[] = [];
  const record = ({ request }: { request: Request }) => {
    if (!new URL(request.url).pathname.endsWith('/presence/activity')) return;
    void request
      .clone()
      .json()
      .then((body: { focused: boolean }) => sent.push(body.focused));
  };
  server.events.on('request:start', record);
  return {
    sent,
    stop: () => {
      server.events.removeListener('request:start', record);
    },
  };
}

// Only a focused window counts as using Aiyori: input without the focus
// reports nothing, losing the focus ends it at once, getting it back
// reports again.
test('a window reports attending only while it has the focus', async () => {
  const focus = vi.spyOn(document, 'hasFocus').mockReturnValue(false);
  const r = reports();
  const hook = renderHook(() => {
    useActivity();
  });
  fireEvent.keyDown(document);
  focus.mockReturnValue(true);
  fireEvent.focus(window);
  await waitFor(() => {
    expect(r.sent).toEqual([true]);
  });
  focus.mockReturnValue(false);
  fireEvent.blur(window);
  await waitFor(() => {
    expect(r.sent).toEqual([true, false]);
  });
  fireEvent(window, new Event('pagehide'));
  await waitFor(() => {
    expect(r.sent).toEqual([true, false, false]);
  });
  hook.unmount();
  r.stop();
  focus.mockRestore();
});

// Focus that moves into a frame of the page blurs the window while the
// document keeps the focus: that is no loss of it.
test('focus moving into a frame of the page reports nothing', async () => {
  const focus = vi.spyOn(document, 'hasFocus').mockReturnValue(true);
  const r = reports();
  const hook = renderHook(() => {
    useActivity();
  });
  await waitFor(() => {
    expect(r.sent).toEqual([true]);
  });
  fireEvent.blur(window);
  await new Promise((settled) => setTimeout(settled, 0));
  fireEvent.keyDown(document);
  await new Promise((settled) => setTimeout(settled, 0));
  expect(r.sent).toEqual([true]);
  hook.unmount();
  r.stop();
  focus.mockRestore();
});
