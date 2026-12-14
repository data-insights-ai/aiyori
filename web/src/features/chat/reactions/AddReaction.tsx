// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import { FaceSlightlySmilingPlus } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import type { Message } from '..';
import { EmojiPicker, emojiOf, recentEmoji, rememberEmoji } from '../emojipicker';
import { useCanReact, useToggleReaction } from './reactionQueries';

/** What the quick reactions offer before the reader reacted with anything
 * in this browser: Mattermost's defaults. */
const defaults = ['👍', '✅', '😄'];

/**
 * The button that opens the emoji picker for a message, for those who may
 * react. Picking an emoji the caller already reacted with takes it back;
 * `onDone` then runs (the action sheet closes).
 */
export function AddReaction({ message, onDone }: { message: Message; onDone?: () => void }) {
  const { t } = useTranslation();
  const toggle = useToggleReaction(message);
  if (!useCanReact(message.channelId)) return null;
  return (
    <EmojiPicker
      label={t('reactions.add')}
      title={t('reactions.pickerTitle')}
      icon={<FaceSlightlySmilingPlus aria-hidden />}
      onPick={(emoji) => {
        const mine = message.reactions.some((r) => r.emoji === emoji && r.reacted);
        toggle.mutate({ emoji, on: !mine });
        onDone?.();
      }}
    />
  );
}

/**
 * The three emoji the reader reacted with last in this browser (custom
 * ones left out), each one press away, as in Mattermost's hover bar.
 */
export function QuickReactions({ message, onDone }: { message: Message; onDone?: () => void }) {
  const { t } = useTranslation();
  const toggle = useToggleReaction(message);
  if (!useCanReact(message.channelId)) return null;
  const recent = recentEmoji().filter((e) => !e.startsWith(':'));
  const quick = [...new Set([...recent, ...defaults])].slice(0, 3);
  return quick.map((emoji) => {
    const mine = message.reactions.some((r) => r.emoji === emoji && r.reacted);
    const known = emojiOf(emoji);
    const name = known ? t(`emoji.${known.name}`) : emoji;
    const label = t(mine ? 'reactions.quickRemove' : 'reactions.quick', { name });
    return (
      <Button
        key={emoji}
        variant="ghost"
        size="sm"
        iconOnly
        aria-label={label}
        aria-pressed={mine}
        title={label}
        onClick={() => {
          rememberEmoji(emoji);
          toggle.mutate({ emoji, on: !mine });
          onDone?.();
        }}
      >
        <span className="quick-reaction" aria-hidden>
          {emoji}
        </span>
      </Button>
    );
  });
}
