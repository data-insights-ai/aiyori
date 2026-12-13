// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Menu } from '@data-insights-ai/ui';
import { MoreHorizontal } from 'lucide-react';
import type { ReactNode } from 'react';

/** The "…" menu of a sidebar section or conversation, named by label. */
export function OptionsMenu({
  label,
  focusId,
  open,
  onOpenChange,
  children,
}: {
  label: string;
  /** What names its button for focus after a change (sidebarFocus). */
  focusId: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  children: ReactNode;
}) {
  return (
    <Menu
      open={open}
      onOpenChange={onOpenChange}
      label={label}
      align="end"
      trigger={(props) => (
        <Button
          {...props}
          variant="ghost"
          size="sm"
          iconOnly
          aria-label={label}
          data-sidebar-focus={focusId}
        >
          <MoreHorizontal aria-hidden />
        </Button>
      )}
    >
      {children}
    </Menu>
  );
}
