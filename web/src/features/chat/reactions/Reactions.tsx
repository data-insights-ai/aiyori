// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Pressable, Tooltip } from '@data-insights-ai/ui';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import './reactions.css';

import { regional } from '../../../i18n/regional';
import { useMe } from '../../identity';
import { AddReaction } from './AddReaction';
import { customEmojiName, CustomEmojiImage, emojiOf, useEmojiByName } from '../emojipicker';
import type { Message } from '..';
import { type Reaction, useCanReact, useToggleReaction } from './reactionQueries';
import { useNames } from '../../people/directory';

/** A message's reactions: one toggle per emoji with its count, pressed
 * when the caller reacted with it, naming who reacted on hover and focus;
 * then the button to add one. A custom emoji shows its image, or its
 * `:name:` once deleted. Nothing for a message without reactions. */
export function Reactions({ message }: { message: Message }) {
  const { t } = useTranslation();
  const toggle = useToggleReaction(message);
  const canReact = useCanReact(message.channelId);
  if (message.deleted || message.reactions.length === 0) return null;
  return (
    <div className="reactions" role="group" aria-label={t('reactions.label')}>
      {message.reactions.map((r) => (
        <ReactionChip
          key={r.emoji}
          reaction={r}
          disabled={!canReact && !r.reacted}
          onToggle={() => {
            toggle.mutate({ emoji: r.emoji, on: !r.reacted });
          }}
        />
      ))}
      <AddReaction message={message} />
    </div>
  );
}

function ReactionChip({
  reaction,
  disabled,
  onToggle,
}: {
  reaction: Reaction;
  disabled: boolean;
  onToggle: () => void;
}) {
  const { t } = useTranslation();
  const who = useWho(reaction);
  const id = useId();
  const custom = useEmojiByName().get(customEmojiName(reaction.emoji) ?? '');
  const known = emojiOf(reaction.emoji);
  const emoji = known ? t(`emoji.${known.name}`) : reaction.emoji;
  return (
    <>
      <Tooltip label={who}>
        <Pressable
          layout="inline"
          className={reaction.reacted ? 'reaction is-mine' : 'reaction'}
          aria-pressed={reaction.reacted}
          aria-label={t('reactions.count', { count: reaction.count, emoji })}
          aria-describedby={id}
          disabled={disabled}
          onClick={onToggle}
        >
          <span aria-hidden>
            {custom ? <CustomEmojiImage emoji={custom} decorative /> : reaction.emoji}
          </span>
          <span className="reaction-count" aria-hidden>
            {reaction.count}
          </span>
        </Pressable>
      </Tooltip>
      <span hidden id={id}>
        {who}
      </span>
    </>
  );
}

/** Who reacted, in the reader's language, the caller last: "Ada, Bob and you". */
function useWho(reaction: Reaction): string {
  const { t, i18n } = useTranslation();
  const name = useNames();
  const me = useMe().data?.id;
  const people = reaction.userIds.filter((id) => id !== me).map(name);
  if (reaction.reacted) people.push(t('reactions.you'));
  return new Intl.ListFormat(regional(i18n.language), { type: 'conjunction' }).format(people);
}
