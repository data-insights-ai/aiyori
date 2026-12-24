// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import { ModeChoice } from '../../../ui/page/settings';
import { useKnownGroups } from '../../chat';
import { PeoplePicker } from '../../people/picker';
import type { Draft } from './draft';
import { SourceField } from './SourceField';

const audiences = ['channel', 'chosen', 'own'] as const;

/** Who sees the rows, and what each choice needs: the people and groups
 * chosen, or the tool called with each reader's connection. */
export function AudienceField({
  draft,
  set,
}: {
  draft: Draft;
  set: (change: Partial<Draft>) => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const groups = useKnownGroups() ?? [];
  const isGroup = (value: string) =>
    groups.some((g) => g.id === value) || draft.groups.includes(value);
  return (
    <>
      <ModeChoice
        name={`${id}-audience`}
        legend={t('dataSets.audience')}
        label={(m) => t(`dataSets.audienceMode.${m}`)}
        hint={(m) => t(`dataSets.audienceHint.${m}`)}
        modes={audiences}
        value={draft.audience}
        onChange={(audience) => {
          set({ audience });
        }}
      />
      {draft.audience === 'chosen' && (
        <PeoplePicker
          id={`${id}-readers`}
          label={t('dataSets.readers')}
          hint={t('dataSets.readersHint')}
          peopleOnly
          also={groups.map((g) => ({ value: g.id, label: g.displayName }))}
          values={[...draft.groups, ...draft.people]}
          onChange={(values) => {
            set({ groups: values.filter(isGroup), people: values.filter((v) => !isGroup(v)) });
          }}
        />
      )}
      {draft.audience === 'own' && <SourceField draft={draft} set={set} />}
    </>
  );
}
