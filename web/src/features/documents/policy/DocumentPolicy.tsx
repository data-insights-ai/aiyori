// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Fact, FactList, Stack } from '@data-insights-ai/ui';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { SaveProblem } from '../../../ui/page/conflict';
import { ModeChoice, SettingsSection, useSettingsDraft } from '../../../ui/page/settings';
import { NumberField } from '../../workspace/settings';
import {
  type DocumentPolicy as Policy,
  type DocumentPolicyChange,
  useDocumentPolicy,
  useSetDocumentPolicy,
} from '../queries';

type Limit = keyof Policy['limits'];

const modes = ['members', 'managers'] as const;

/** The limits as an admin sees them, sizes in KiB. */
const limits: readonly { name: Limit; unit: number }[] = [
  { name: 'perConversation', unit: 1 },
  { name: 'blocks', unit: 1 },
  { name: 'stateBytes', unit: 1024 },
  { name: 'commitBytes', unit: 1024 },
];

interface Draft {
  creators: Policy['creators'];
  limits: Record<Limit, string>;
}

const each = <T,>(of: (l: (typeof limits)[number]) => T) =>
  Object.fromEntries(limits.map((l) => [l.name, of(l)])) as Record<Limit, T>;

const draftOf = (p: Policy): Draft => ({
  creators: p.creators,
  limits: each(({ name, unit }) => String(Math.floor(p.limits[name] / unit))),
});

const changeOf = (d: Draft, base: Policy): DocumentPolicyChange => ({
  version: base.version,
  creators: d.creators,
  limits: each(({ name, unit }) => Number(d.limits[name]) * unit),
});

const highest = (p: Policy, l: (typeof limits)[number]) => Math.floor(p.ceilings[l.name] / l.unit);

const wrong = (p: Policy, l: (typeof limits)[number], raw: string) => {
  const v = Number(raw);
  return raw.trim() === '' || !Number.isInteger(v) || v < 1 || v > highest(p, l);
};

/** Administration → Documents: who creates them and how large they get,
 * within the operator's ceilings. */
export function DocumentPolicy() {
  const { t } = useTranslation();
  const policy = useDocumentPolicy();
  return (
    <Stack gap={16}>
      <p className="hint">{t('documents.policy.intro')}</p>
      <ErrorText error={policy.error} />
      {policy.data && <PolicyForm stored={policy.data} reload={policy.refetch} />}
    </Stack>
  );
}

function PolicyForm({
  stored,
  reload,
}: {
  stored: Policy;
  reload: () => Promise<{ data?: Policy | undefined }>;
}) {
  const { t } = useTranslation();
  const id = useId();
  const save = useSetDocumentPolicy();
  const { draft, set, restart, section } = useSettingsDraft(stored, draftOf, changeOf, save);
  const invalid = limits.some((l) => wrong(stored, l, draft.limits[l.name]));
  return (
    <SettingsSection
      title={t('documents.policy.title')}
      facts={
        <FactList layout="stacked">
          <Fact label={t('documents.policy.creators')}>
            {t(`documents.policy.creatorsMode.${stored.creators}`)}
          </Fact>
          {limits.map((l) => (
            <Fact key={l.name} label={t(`documents.policy.limits.${l.name}`)}>
              {draftOf(stored).limits[l.name]}
            </Fact>
          ))}
        </FactList>
      }
      {...section}
      onSave={(done) => {
        // The field says what is wrong; the server would refuse it.
        if (!invalid) section.onSave(done);
      }}
    >
      <Stack gap={16}>
        <ModeChoice
          name={`${id}-creators`}
          legend={t('documents.policy.creators')}
          label={(m) => t(`documents.policy.creatorsMode.${m}`)}
          hint={(m) => t(`documents.policy.creatorsHint.${m}`)}
          modes={modes}
          value={draft.creators}
          onChange={(creators) => {
            set({ creators });
          }}
        />
        {limits.map((l) => {
          const range = t('documents.policy.between', { hi: highest(stored, l) });
          return (
            <NumberField
              key={l.name}
              id={`${id}-${l.name}`}
              label={t(`documents.policy.limits.${l.name}`)}
              hint={range}
              error={wrong(stored, l, draft.limits[l.name]) ? range : undefined}
              value={draft.limits[l.name]}
              min={1}
              max={highest(stored, l)}
              onChange={(v) => {
                set({ limits: { ...draft.limits, [l.name]: v } });
              }}
            />
          );
        })}
        <SaveProblem
          error={save.error}
          conflict={t('documents.policy.conflict')}
          invalid={t('documents.policy.invalid')}
          reload={reload}
          restart={restart}
        />
      </Stack>
    </SettingsSection>
  );
}
