// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { ComboBox } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { maxChannelSearch, useChannelLookup, useChannelSearch } from '../chat/channels';

/** One channel an admin manages something for, found by typing its name:
 * their conversations and the public channels the server finds, so it
 * reaches every channel without listing them. Direct and end-to-end
 * encrypted conversations take nothing of this. The field holds the
 * channel's "#name", unique as channel names are; `onChange` gets its id,
 * or '' while the text names none. With `owned` (someone who is not an
 * admin) it finds only the channels the caller owns. */
export function ChannelField({
  id,
  label,
  value,
  onChange,
  required = false,
  owned = false,
  hint,
  hintTone,
}: {
  id: string;
  label: string;
  value: string;
  onChange: (channelId: string) => void;
  required?: boolean;
  owned?: boolean;
  /** The line under the field; `error` when it says what is wrong. */
  hint?: string | undefined;
  hintTone?: 'neutral' | 'error' | undefined;
}) {
  const { t } = useTranslation();
  const lookup = useChannelLookup();
  const [typed, setTyped] = useState<string | null>(null);
  const chosen = lookup(value);
  const text = typed ?? (chosen?.name ? `#${chosen.name}` : '');
  const candidates = useChannelSearch(typed ?? '', { publicToo: !owned }).filter(
    (c) => c.kind !== 'direct' && !c.encrypted && c.name && (!owned || c.role === 'owner'),
  );
  const suggestions = candidates.map((c) => ({
    value: `#${c.name ?? ''}`,
    label: `#${c.name ?? ''}`,
  }));
  return (
    <ComboBox
      id={id}
      label={label}
      value={text}
      onValueChange={(next) => {
        // The field takes no length (a design system gap); the server
        // searches at most this much, after the "#".
        const cut = next.slice(0, maxChannelSearch + 1);
        setTyped(cut);
        onChange(candidates.find((c) => `#${c.name ?? ''}` === cut)?.id ?? '');
      }}
      suggestions={suggestions}
      toggleLabel={t('chat.picker.toggle')}
      emptyLabel={t('chat.picker.empty')}
      placeholder={t('chat.picker.placeholder')}
      required={required}
      {...(hint ? { hint, ...(hintTone ? { hintTone } : {}) } : {})}
      autoComplete="off"
    />
  );
}
