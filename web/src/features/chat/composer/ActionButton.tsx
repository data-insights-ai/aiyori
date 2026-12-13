// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import { SendHorizontal } from 'lucide-react';
import { type PointerEvent, useContext, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useTouchLayout } from '../../../ui/media';
import type { EmptyAction } from '../../slots';
import { ComposerPill } from './ComposerPanel';
import type { useDraft } from './useDraft';
import './composer.css';

/** How long a finger rests on Send before its menu opens, as on iOS. */
const holdMs = 500;

/**
 * The pill's last button, filled, as messengers have it: an action's
 * button while there is nothing to send, and while it is on
 * (`emptyAction`: Dictate); otherwise Send, greyed while there is
 * nothing to send, and Schedule, a clock, while a time to send later is
 * set (`sendAs`). It stays one element, so the focus stays on it as it
 * changes. A right-click at a desk and a long press on a phone open the
 * menu an action puts around Send (`sendMenu`, Send later's times), as
 * Slack, WhatsApp and Telegram have it. On a touch screen its tooltip
 * says the keys that send, as Enter adds a line there.
 */
// Outside a composer's pill (a test of the button alone) the menu opens
// against its button.
const noPill = { current: null };

export function ActionButton({ d, id }: { d: ReturnType<typeof useDraft>; id: string }) {
  const { t } = useTranslation();
  const [menu, setMenu] = useState(false);
  const empty = d.markdown.trim() === '' && d.files === 0 && !d.busy;
  const offered = d.views.find((v) => v.emptyAction)?.emptyAction;
  const other = offered && (offered.on || empty) ? offered : undefined;
  const wrap = d.views.find((v) => v.sendMenu)?.sendMenu;
  const pill = useContext(ComposerPill) ?? noPill;
  const open = (next: boolean) => {
    setMenu(next && !empty && !other);
  };
  const button = (ref?: (node: HTMLButtonElement | null) => void) => (
    <TheButton
      d={d}
      id={id}
      empty={empty}
      other={other}
      onMenu={() => {
        open(true);
      }}
      buttonRef={ref}
    />
  );
  return (
    <>
      {wrap
        ? wrap({
            open: menu && !empty && !other,
            onOpenChange: open,
            trigger: ({ ref }) => button(ref),
            anchor: pill,
          })
        : button()}
      <span hidden id={`${id}-empty`}>
        {other ? other.title : t('chat.composer.nothingToSend')}
      </span>
    </>
  );
}

function TheButton({
  d,
  id,
  empty,
  other,
  onMenu,
  buttonRef,
}: {
  d: ReturnType<typeof useDraft>;
  id: string;
  empty: boolean;
  other: EmptyAction | undefined;
  onMenu: () => void;
  buttonRef: ((node: HTMLButtonElement | null) => void) | undefined;
}) {
  const touch = useTouchLayout();
  const self = useRef<HTMLButtonElement | null>(null);
  const openMenu = onMenu;
  const hold = useHold(openMenu);
  const { label, icon, title } = useLook(d, other);
  // An empty draft's Send and a blocked Schedule say why (Composer): the
  // button stays in its place and in the tab order, greyed, says so, and
  // does nothing (aria-disabled, which Button keeps and honours).
  const inert = !other && (empty || d.sendBlocked !== undefined);
  return (
    <Button
      ref={(el: HTMLButtonElement | null) => {
        self.current = el;
        buttonRef?.(el);
      }}
      type={inert || other ? 'button' : 'submit'}
      aria-disabled={inert}
      {...(other && { 'aria-pressed': other.on })}
      variant="primary"
      iconOnly
      className={d.sendAs?.external ? 'composer-send composer-send-external' : 'composer-send'}
      aria-label={label}
      // On a touch screen Enter adds a line; an attached keyboard sends so.
      {...(touch && !empty && !other && { 'aria-keyshortcuts': 'Control+Enter Meta+Enter' })}
      title={title}
      aria-describedby={
        other || empty ? `${id}-empty` : d.sendBlocked === undefined ? undefined : `${id}-blocked`
      }
      loading={d.busy}
      onContextMenu={(event) => {
        if (empty || other) return;
        event.preventDefault();
        openMenu();
      }}
      {...hold.handlers}
      onClick={(event) => {
        // The press that opened the menu sends nothing.
        if (hold.took()) event.preventDefault();
        else other?.press();
      }}
    >
      {icon}
    </Button>
  );
}

/** The button's name, icon and tooltip: an action's while there is
 * nothing to send or while it is on (Dictate), Send with the keys that
 * send, or what an action does instead (Schedule). */
function useLook(d: ReturnType<typeof useDraft>, other: EmptyAction | undefined) {
  const { t } = useTranslation();
  const touch = useTouchLayout();
  if (other) return { label: other.label, icon: other.icon, title: other.title };
  if (d.sendAs) return { label: d.sendAs.label, icon: d.sendAs.icon, title: d.sendAs.label };
  const send = t('chat.composer.send');
  return {
    label: send,
    icon: <SendHorizontal aria-hidden />,
    title: touch ? t('chat.composer.sendShortcut') : `${send}: ${d.sendKey.hint ?? ''}`,
  };
}

/** A finger held on the button: `onHold` after holdMs, unless it lifts or
 * moves first; `took` tells the click that follows that the hold took it. */
function useHold(onHold: () => void) {
  const timer = useRef<number>(undefined);
  const held = useRef(false);
  const stop = () => {
    window.clearTimeout(timer.current);
  };
  return {
    took: () => {
      const was = held.current;
      held.current = false;
      return was;
    },
    handlers: {
      onPointerDown: (event: PointerEvent) => {
        if (event.pointerType !== 'touch') return;
        held.current = false;
        timer.current = window.setTimeout(() => {
          held.current = true;
          onHold();
        }, holdMs);
      },
      onPointerUp: stop,
      onPointerCancel: stop,
      onPointerLeave: stop,
    },
  };
}
