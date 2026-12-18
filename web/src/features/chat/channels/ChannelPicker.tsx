// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { MultiComboBox } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { maxChannelSearch, useChannelLookup, useChannelSearch } from './channelLookup';
import { useTitle, type Channel } from '..';

/** Names channels by id for the person `me`; one it cannot read by its id. */
export function useChannelLabel(me: string) {
  const title = useTitle();
  const lookup = useChannelLookup();
  return (id: string) => {
    const c = lookup(id);
    return c ? title(c, me) : id;
  };
}

/**
 * Chooses channels by typing their names: the caller's conversations and
 * the public channels the server finds for the text, or of those only
 * what `readableBy` can use too. The chosen ones keep their names by
 * lookup while another search runs.
 */
export function ChannelPicker({
  id,
  label,
  hint,
  hintTone = 'neutral',
  me,
  values,
  onChange,
  readableBy,
  writable = false,
}: {
  id: string;
  label: string;
  hint: string;
  /** `error` when the hint says what is wrong with the choice. */
  hintTone?: 'neutral' | 'error';
  me: string;
  values: string[];
  onChange: (values: string[]) => void;
  readableBy?: string | undefined;
  /** Only the conversations the person may post in: a member, not archived, not encrypted. */
  writable?: boolean;
}) {
  const { t } = useTranslation();
  const title = useTitle();
  const [query, setQuery] = useState('');
  const lookup = useChannelLookup();
  const named = (c: Channel) => title(c, me);
  // One may post only where one is a member, which one's own list holds.
  const found = useChannelSearch(query, { readableBy, publicToo: !writable, title: named });
  const chosen = values.map((v) => lookup(v)).filter((c) => c !== undefined);
  const options = [...chosen, ...found.filter((c) => !values.includes(c.id))]
    .filter((c) => !writable || (c.role !== undefined && !c.archived && !c.encrypted))
    .map((c) => ({ value: c.id, label: named(c), detail: [t(`chat.picker.${c.kind}`)] }));
  return (
    <MultiComboBox
      id={id}
      label={label}
      hint={hint}
      hintTone={hintTone}
      options={options}
      values={values}
      onChange={onChange}
      // The field takes no length for a search (a design system gap), so
      // the query is cut to what the server takes.
      onQueryChange={(q) => {
        setQuery(q.slice(0, maxChannelSearch));
      }}
      toggleLabel={t('chat.picker.toggle')}
      emptyLabel={t('chat.picker.empty')}
      removeLabel={(name) => t('chat.picker.remove', { name })}
      placeholder={t('chat.picker.placeholder')}
    />
  );
}
