// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Editor } from '@tiptap/core';
import { Button, Dialog, Flyout, FlyoutTrigger } from '@data-insights-ai/ui';
import { type ReactNode, type RefObject, createContext, useContext, useId } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';

import { usePhoneLayoutOnOpen } from '../../../ui/media';
import './composer.css';

/** The composer's pill: what a button in it opens rises over the whole
 * pill, not over the button alone, so it covers neither the text nor the
 * pill's edge (the design system's Menu and Flyout anchor). */
export const ComposerPill = createContext<RefObject<HTMLElement | null> | undefined>(undefined);

/**
 * A round button in the composer's pill and what it opens: at a desk a
 * panel beside it in the top layer (the design system's Flyout), on a
 * phone a sheet from the bottom edge, as the phone chat apps have it. The
 * panel is named `label` and takes the focus (its search, if it has one);
 * a press outside and Escape close it, and Escape gives the button the
 * focus back. A menu or dialog a tool opens from it (send later's time)
 * keeps it open. `atStart`: the button stands at the pill's start, and its
 * panel lines up with the pill's start, not its end.
 */
export function ComposerPanel({
  label,
  icon,
  className,
  open,
  onOpenChange,
  atStart = false,
  children,
}: {
  label: string;
  icon: ReactNode;
  className: string;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  atStart?: boolean;
  children: ReactNode;
}) {
  const { t } = useTranslation();
  const phone = usePhoneLayoutOnOpen(open);
  const id = useId();
  const pill = useContext(ComposerPill);
  const button = (
    <Button
      type="button"
      variant="ghost"
      iconOnly
      className={className}
      aria-label={label}
      title={label}
      aria-haspopup="dialog"
      aria-expanded={open}
      {...(open && !phone ? { 'aria-controls': id } : {})}
      onClick={() => {
        onOpenChange(!open);
      }}
    >
      {icon}
    </Button>
  );
  if (!phone)
    return (
      <Flyout
        id={id}
        title={label}
        size="sm"
        open={open}
        onOpenChange={onOpenChange}
        {...(pill ? { anchor: pill } : {})}
        align={atStart ? 'start' : 'end'}
      >
        <FlyoutTrigger>{button}</FlyoutTrigger>
        {open && <div className="composer-panel">{children}</div>}
      </Flyout>
    );
  return (
    <>
      {button}
      {open &&
        // In a portal: the composer is a form, and a dialog's own form
        // inside it would submit the composer.
        createPortal(
          <Dialog
            open
            placement="bottom"
            title={label}
            closeLabel={t('chat.thread.close')}
            onClose={() => {
              onOpenChange(false);
            }}
          >
            {children}
          </Dialog>,
          document.body,
        )}
    </>
  );
}

/** Gives the text the focus once a closed panel gave it back to its
 * button, unless a panel, menu or dialog took it since (one opened again
 * at once). In that frame: the editor's own focus command waits one more,
 * long enough to close a menu just opened. */
export function focusFieldAfter(editor: Editor | undefined) {
  requestAnimationFrame(() => {
    const layer = document.activeElement?.closest('[role="menu"], [role="dialog"], dialog');
    if (editor && !editor.isDestroyed && !layer) editor.view.focus();
  });
}
