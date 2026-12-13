// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { MenuItem } from '@data-insights-ai/ui';
import { type ReactNode, useState } from 'react';

/**
 * A menu whose items may open a dialog: the dialog lives beside the menu,
 * so it outlives the menu closing. `close` shuts the menu, `done` the
 * dialog.
 */
export function useMenuWithDialog<D>() {
  const [open, setOpen] = useState(false);
  const [dialog, setDialog] = useState<D>();
  return {
    open,
    setOpen,
    dialog,
    setDialog,
    close: () => {
      setOpen(false);
    },
    done: () => {
      setDialog(undefined);
    },
  };
}

/** A menu item that closes its menu, then runs; `tone` marks one that
 * destroys. */
export function closingItem(close: () => void) {
  return function item(label: string, run: () => void, tone?: 'danger'): ReactNode {
    return (
      <MenuItem
        {...(tone ? { tone } : {})}
        onSelect={() => {
          close();
          run();
        }}
      >
        {label}
      </MenuItem>
    );
  };
}
