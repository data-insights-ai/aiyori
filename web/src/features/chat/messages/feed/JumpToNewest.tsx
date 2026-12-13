// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import { ArrowDown } from 'lucide-react';
import { type MouseEvent } from 'react';
import { useTranslation } from 'react-i18next';
import './feed.css';

/** Whether a jump button's press takes the focus to the message it jumps
 * to: a key's or a screen reader's press (no pointer, detail 0), or a
 * click on the button while it holds the focus, which would be lost with
 * it. A tap leaves the focus where it was: iOS does not focus a tapped
 * button, and a message focused by script there drew its focus ring. */
export function movesFocus(event: MouseEvent<HTMLElement>): boolean {
  return event.detail === 0 || event.currentTarget === document.activeElement;
}

/** Over the feed's bottom edge while the reader is above the newest
 * message: how many arrived below, and the way back to them. */
export function JumpToNewest({
  hidden,
  unseen,
  onJump,
}: {
  hidden: boolean;
  unseen: number;
  /** `focus`: see movesFocus. */
  onJump: (focus: boolean) => void;
}) {
  const { t } = useTranslation();
  if (hidden) return null;
  return (
    <div className="msg-jump">
      <Button
        variant="secondary"
        size="sm"
        onClick={(event) => {
          onJump(movesFocus(event));
        }}
      >
        <ArrowDown aria-hidden />
        {unseen > 0 ? t('chat.feed.newBelow', { count: unseen }) : t('chat.feed.jump')}
      </Button>
    </div>
  );
}
