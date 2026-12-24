// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useRouterState } from '@tanstack/react-router';
import { createContext, type ReactNode, useContext, useState } from 'react';

import { PartBoundary } from '../PartBoundary';

/** Renders a dialog, given what closes it. */
type Render = (close: () => void) => ReactNode;

const Hold = createContext<((dialog: Render) => void) | null>(null);

/** Holds the dialogs of what the frame puts elsewhere when a phone is
 * turned: the conversation list is the phone's start screen and a desk's
 * sidebar, so a dialog of its own would go with it and what was typed. */
export function HeldDialogs({ children }: { children: ReactNode }) {
  const path = useRouterState({ select: (s) => s.location.pathname });
  const [held, setHeld] = useState<{ path: string; render: Render } | null>(null);
  // Another page (Back on a phone) leaves the dialog behind.
  if (held && held.path !== path) setHeld(null);
  return (
    <Hold
      value={(render) => {
        setHeld({ path, render });
      }}
    >
      {children}
      {/* A dialog that fails goes alone, not with the frame around it. */}
      {held && (
        <PartBoundary quiet>
          {held.render(() => {
            setHeld(null);
          })}
        </PartBoundary>
      )}
    </Hold>
  );
}

/** Opens a dialog in the frame's HeldDialogs, where it outlives the part
 * that opened it. */
export function useHoldDialog(): (dialog: Render) => void {
  const hold = useContext(Hold);
  if (!hold) throw new Error('useHoldDialog outside HeldDialogs');
  return hold;
}
