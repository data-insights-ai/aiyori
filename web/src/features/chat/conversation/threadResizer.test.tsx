// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { fireEvent, screen } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { engineering, releaseThread, renderChat } from '../testing';

// jsdom lays nothing out; the chat's frame is 1400 px wide here.
const width = Object.getOwnPropertyDescriptor(HTMLElement.prototype, 'clientWidth');
beforeEach(() => {
  Object.defineProperty(HTMLElement.prototype, 'clientWidth', {
    configurable: true,
    get: () => 1400,
  });
});
afterEach(() => {
  if (width) Object.defineProperty(HTMLElement.prototype, 'clientWidth', width);
});

test('the thread is resized with the keyboard and keeps its width on this device', async () => {
  renderChat(`/channels/${engineering}?thread=${releaseThread}`);
  const divider = await screen.findByRole('separator', { name: 'Resize the thread' });
  expect(divider).toHaveAttribute('aria-controls', 'thread-pane');
  expect(divider).toHaveAttribute('aria-valuenow', '416');
  divider.focus();
  await userEvent.keyboard('{ArrowLeft}{ArrowLeft}');
  expect(divider).toHaveAttribute('aria-valuenow', '448');
  expect(localStorage.getItem('aiyori.threadWidth')).toBe('448');
  await userEvent.keyboard('{Home}');
  expect(divider).toHaveAttribute('aria-valuenow', '320');
  await userEvent.keyboard('{End}');
  expect(divider).toHaveAttribute('aria-valuenow', '920');
});

test('a drag shows the width as it goes and keeps it when it ends, a cancel too', async () => {
  renderChat(`/channels/${engineering}?thread=${releaseThread}`);
  const divider = await screen.findByRole('separator', { name: 'Resize the thread' });
  divider.setPointerCapture = vi.fn();
  const frame = divider.parentElement;
  if (!frame) throw new Error('no frame');
  frame.getBoundingClientRect = () => ({ right: 1400 }) as DOMRect;
  fireEvent.pointerDown(divider, { pointerId: 1 });
  fireEvent.pointerMove(divider, { clientX: 900 });
  expect(divider).toHaveAttribute('aria-valuenow', '500');
  expect(localStorage.getItem('aiyori.threadWidth')).toBeNull();
  fireEvent.pointerUp(divider);
  expect(localStorage.getItem('aiyori.threadWidth')).toBe('500');
  fireEvent.pointerDown(divider, { pointerId: 2 });
  fireEvent.pointerMove(divider, { clientX: 1000 });
  fireEvent.pointerCancel(divider);
  expect(localStorage.getItem('aiyori.threadWidth')).toBe('400');
});

test('the thread head sets the width in steps without dragging', async () => {
  renderChat(`/channels/${engineering}?thread=${releaseThread}`);
  const divider = await screen.findByRole('separator', { name: 'Resize the thread' });
  await userEvent.click(screen.getByRole('button', { name: 'Thread width' }));
  expect(await screen.findByRole('menuitemradio', { name: 'Medium' })).toHaveAttribute(
    'aria-checked',
    'true',
  );
  await userEvent.click(screen.getByRole('menuitemradio', { name: 'Wide' }));
  expect(divider).toHaveAttribute('aria-valuenow', '920');
  expect(localStorage.getItem('aiyori.threadWidth')).toBe('920');
});
