// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import { X } from 'lucide-react';
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { movesFocus } from '../feed';
import './newMessages.css';

/** The divider inside the first unread message's article. */
export function NewMessagesLine() {
  const { t } = useTranslation();
  return (
    <div className="msg-new-line">
      <span className="msg-new-label">{t('chat.unread.line')}</span>
    </div>
  );
}

/**
 * Above the messages while the line is there: a button to jump to the
 * first unread message, which first opens the pages at the read position
 * when it is not loaded (`line.reach`, one request), and one to put the
 * bar away. `onJump` brings that message into view and
 * focuses it when the press asks for that (movesFocus); the feed renders
 * only the rows in view. Once that message has been `seen` the bar
 * shows nothing; it stays mounted, so a jump already asked for
 * finishes. A bar that goes while it holds focus hands it to `onLeave`
 * (the feed), so focus is not lost to the page.
 */
export function JumpToUnread({
  line,
  seen,
  onJump,
  onLeave,
}: {
  /** `loaded` is false while older pages may still hold an earlier unread
   * message; `reach` opens the pages at the read position. */
  line: { loaded: boolean; reach: () => Promise<unknown> };
  seen: boolean;
  onJump: (focus: boolean) => void;
  onLeave: () => void;
}) {
  const { t } = useTranslation();
  const [hidden, setHidden] = useState(false);
  const [reaching, setReaching] = useState(false);
  const bar = useFocusHandOver(onLeave);
  // A jump waits for the pages it opens; each render tries again, also
  // once the bar shows nothing, so a jump asked for finishes.
  const pending = useRef<boolean>(undefined);
  const tryJump = () => {
    const focus = pending.current;
    if (focus === undefined || reaching || !line.loaded) return;
    pending.current = undefined;
    onJump(focus);
  };
  useEffect(tryJump);

  if (hidden || seen) return null;
  return (
    <div ref={bar} className="msg-unread-bar">
      <Button
        variant="secondary"
        size="sm"
        loading={reaching}
        onClick={(event) => {
          pending.current = movesFocus(event);
          if (line.loaded) {
            tryJump();
            return;
          }
          setReaching(true);
          void line.reach().finally(() => {
            setReaching(false);
          });
        }}
      >
        {t('chat.unread.jump')}
      </Button>
      <Button
        variant="ghost"
        size="sm"
        iconOnly
        aria-label={t('chat.unread.dismiss')}
        title={t('chat.unread.dismiss')}
        onClick={() => {
          setHidden(true);
        }}
      >
        <X aria-hidden />
      </Button>
    </div>
  );
}

/** A ref for an element that, when it goes while focus is inside it,
 * calls `leave` to put focus elsewhere. React detaches refs before it
 * removes the element, so the element still holds focus then. */
function useFocusHandOver(leave: () => void) {
  const latest = useRef(leave);
  useLayoutEffect(() => {
    latest.current = leave;
  });
  return useCallback((el: HTMLElement | null) => {
    if (!el) return;
    return () => {
      if (el.contains(document.activeElement)) latest.current();
    };
  }, []);
}
