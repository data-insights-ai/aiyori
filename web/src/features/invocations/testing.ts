// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { waitFor } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

/** Turns a switch that reads `from` over and back, waiting for the server
 * each time. */
export async function turnOverAndBack(toggle: HTMLElement, from: boolean) {
  for (const state of [!from, from]) {
    await userEvent.click(toggle);
    await waitFor(() => {
      expect(toggle).toHaveAttribute('aria-checked', String(state));
    });
  }
}
