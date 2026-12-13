// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { ComboBox } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { maxUserSearch, useUserPages } from '..';
import { usePersonLookup } from '../../people/directory';

type User = components['schemas']['User'];

/** What the field holds for an account, which must tell it from every
 * other, since the design system's ComboBox holds text, not an id: name
 * and address, unique as addresses are; without one (a service account,
 * an assistant) its name, kind and the end of its id, as two assistants
 * may share a name. */
function useTextOf() {
  const { t } = useTranslation();
  return (u: User) =>
    u.email
      ? `${u.displayName} <${u.email}>`
      : t(`identity.account.${u.kind}`, { name: u.displayName, ref: u.id.slice(-8) });
}

/** One account, found by typing its name or address (listUsers, for
 * admins), of `kind` when given: a single choice that works with
 * thousands. `onChange` gets the account's id, or '' while the text
 * names none. */
export function AccountField({
  id,
  label,
  value,
  onChange,
  kind,
  placeholder,
  hideLabel = false,
}: {
  id: string;
  label: string;
  value: string;
  onChange: (userId: string) => void;
  kind?: User['kind'];
  placeholder?: string;
  /** Keeps the label for assistive technology only, as in a filter bar. */
  hideLabel?: boolean;
}) {
  const { t } = useTranslation();
  const textOf = useTextOf();
  const lookup = usePersonLookup();
  // What was typed, and for which value: a value changed from outside
  // (a filter reset) shows its own name again.
  const [typed, setTyped] = useState({ text: '', for: '' });
  const own = typed.for === value;
  const found = useUserPages(own ? typed.text : '', kind, 20);
  const accounts = found.data?.pages[0]?.items ?? [];
  const text =
    own && typed.text !== '' ? typed.text : value ? (lookup(value)?.displayName ?? '') : '';
  return (
    <ComboBox
      id={id}
      label={label}
      hideLabel={hideLabel}
      value={text}
      onValueChange={(next) => {
        // The field takes no length (a design system gap); listUsers
        // searches at most this much.
        const cut = next.slice(0, maxUserSearch);
        const picked = accounts.find((u) => textOf(u) === cut)?.id ?? '';
        setTyped({ text: cut, for: picked });
        onChange(picked);
      }}
      suggestions={accounts.map((u) => ({ value: textOf(u), label: textOf(u) }))}
      toggleLabel={t('people.toggle')}
      emptyLabel={t('people.none')}
      autoComplete="off"
      {...(placeholder === undefined ? {} : { placeholder })}
    />
  );
}
