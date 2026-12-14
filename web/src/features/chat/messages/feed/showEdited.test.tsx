// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { renderHook } from '@testing-library/react';

import { useEditInView, useShowEdited } from './showEdited';

// The frame after the design system's scroll runs at once here.
beforeEach(() => {
  vi.stubGlobal('requestAnimationFrame', (run: FrameRequestCallback) => {
    run(0);
    return 1;
  });
});
afterEach(() => {
  vi.unstubAllGlobals();
});

type Props = { key: string | undefined; index: number; keyboard: boolean };

function setup(initial: Props) {
  const scrollToIndex = vi.fn();
  const scroller = { scrollToIndex };
  const view = renderHook(
    (p: Props) => {
      useShowEdited(scroller, p.key, p.index, p.keyboard);
    },
    { initialProps: initial },
  );
  return { scrollToIndex, rerender: view.rerender };
}

test('the keyboard coming in for an edit scrolls the virtualizer to the message, not the frame', () => {
  const { scrollToIndex, rerender } = setup({ key: 'm7', index: 7, keyboard: false });
  expect(scrollToIndex).not.toHaveBeenCalled();
  rerender({ key: 'm7', index: 7, keyboard: true });
  expect(scrollToIndex).toHaveBeenCalledWith(7, { align: 'start' });
});

test('once per edit: the keyboard coming back leaves the reader where they are', () => {
  const { scrollToIndex, rerender } = setup({ key: 'm7', index: 7, keyboard: true });
  rerender({ key: 'm7', index: 7, keyboard: false });
  rerender({ key: 'm7', index: 7, keyboard: true });
  expect(scrollToIndex).toHaveBeenCalledTimes(1);
  // The next edit shows its message again.
  rerender({ key: undefined, index: -1, keyboard: false });
  rerender({ key: 'm3', index: 3, keyboard: true });
  expect(scrollToIndex).toHaveBeenLastCalledWith(3, { align: 'start' });
  expect(scrollToIndex).toHaveBeenCalledTimes(2);
});

test('the edit form asks the virtualizer, a long message to its start, with one function', () => {
  const scrollToIndex = vi.fn();
  const scroller = { scrollToIndex };
  const { result, rerender } = renderHook(
    (p: { index: number }) => useEditInView(scroller, p.index),
    {
      initialProps: { index: 7 },
    },
  );
  const first = result.current;
  result.current(true);
  expect(scrollToIndex).toHaveBeenLastCalledWith(7, { align: 'start' });
  // A message arriving moves the edited one; the form keeps its function.
  rerender({ index: 8 });
  expect(result.current).toBe(first);
  result.current(false);
  expect(scrollToIndex).toHaveBeenLastCalledWith(8, { align: 'auto' });
});
