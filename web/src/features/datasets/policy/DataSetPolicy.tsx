// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Checkbox, Fact, FactList, Stack } from '@data-insights-ai/ui';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { ListStates } from '../../../ui/lists/listStates';
import { SaveProblem } from '../../../ui/page/conflict';
import { SettingsSection, useSettingsDraft } from '../../../ui/page/settings';
import { NumberField } from '../../workspace/settings';
import '../settings/settings.css';
import {
  type DataSetPolicy as Policy,
  type DataSetPolicyChange,
  useDataSetPolicy,
  useDataSetTools,
  useSetDataSetPolicy,
} from '../queries';

const limits = ['perChannel', 'rows', 'writesPerMinute'] as const;
type Limit = (typeof limits)[number];

interface Draft {
  limits: Record<Limit, string>;
  tools: string[];
}

const each = <T,>(of: (l: Limit) => T) =>
  Object.fromEntries(limits.map((l) => [l, of(l)])) as Record<Limit, T>;

const draftOf = (p: Policy): Draft => ({
  limits: each((l) => String(p.limits[l])),
  tools: p.tools,
});

const changeOf = (d: Draft, base: Policy): DataSetPolicyChange => ({
  version: base.version,
  limits: each((l) => Number(d.limits[l])),
  tools: d.tools,
});

const wrong = (p: Policy, l: Limit, raw: string) => {
  const v = Number(raw);
  return raw.trim() === '' || !Number.isInteger(v) || v < 1 || v > p.ceilings[l];
};

/** Administration → Data sets: how many and how large they get, within
 * the operator's ceilings, and which reading tools a data set may call
 * with each reader's own connection. */
export function DataSetPolicy() {
  const { t } = useTranslation();
  const policy = useDataSetPolicy();
  return (
    <Stack gap={16}>
      <p className="hint">{t('dataSets.policy.intro')}</p>
      <ListStates pending={policy.isPending} error={<ErrorText error={policy.error} />} />
      {policy.data && <PolicyForm stored={policy.data} reload={policy.refetch} />}
    </Stack>
  );
}

interface Stored {
  stored: Policy;
  reload: ReturnType<typeof useDataSetPolicy>['refetch'];
}

function PolicyForm({ stored, reload }: Stored) {
  const { t } = useTranslation();
  const id = useId();
  const save = useSetDataSetPolicy();
  const { draft, set, restart, section } = useSettingsDraft(stored, draftOf, changeOf, save);
  const invalid = limits.some((l) => wrong(stored, l, draft.limits[l]));
  return (
    <SettingsSection
      title={t('dataSets.policy.title')}
      facts={
        <FactList layout="stacked">
          {limits.map((l) => (
            <Fact key={l} label={t(`dataSets.policy.limits.${l}`)}>
              {String(stored.limits[l])}
            </Fact>
          ))}
          <Fact label={t('dataSets.policy.tools')}>
            {stored.tools.join(', ') || t('dataSets.policy.noTools')}
          </Fact>
        </FactList>
      }
      {...section}
      onSave={(done) => {
        // The field says what is wrong; the server would refuse it.
        if (!invalid) section.onSave(done);
      }}
    >
      <Stack gap={16}>
        {limits.map((l) => {
          const range = t('dataSets.policy.between', { hi: stored.ceilings[l] });
          return (
            <NumberField
              key={l}
              id={`${id}-${l}`}
              label={t(`dataSets.policy.limits.${l}`)}
              hint={range}
              error={wrong(stored, l, draft.limits[l]) ? range : undefined}
              value={draft.limits[l]}
              min={1}
              max={stored.ceilings[l]}
              onChange={(v) => {
                set({ limits: { ...draft.limits, [l]: v } });
              }}
            />
          );
        })}
        <ToolsField
          chosen={draft.tools}
          onChange={(tools) => {
            set({ tools });
          }}
        />
        <SaveProblem
          error={save.error}
          conflict={t('dataSets.policy.conflict')}
          invalid={t('dataSets.policy.invalid')}
          reload={reload}
          restart={restart}
        />
      </Stack>
    </SettingsSection>
  );
}

/** The reading tools to release; one released before stays listed while
 * its connector is off, so it can be taken back. */
function ToolsField({
  chosen,
  onChange,
}: {
  chosen: string[];
  onChange: (tools: string[]) => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const tools = useDataSetTools();
  const names = [...new Set([...(tools.data ?? []).map((x) => x.name), ...chosen])];
  return (
    <fieldset className="data-set-fields">
      <legend>{t('dataSets.policy.tools')}</legend>
      <Stack gap={8}>
        <p className="hint">{t('dataSets.policy.toolsHint')}</p>
        <ErrorText error={tools.error} />
        {names.map((name) => {
          const description = tools.data?.find((x) => x.name === name)?.description;
          return (
            <Checkbox
              key={name}
              id={`${id}-${name}`}
              label={description ? `${name}: ${description}` : name}
              checked={chosen.includes(name)}
              onChange={(e) => {
                onChange(e.target.checked ? [...chosen, name] : chosen.filter((x) => x !== name));
              }}
            />
          );
        })}
      </Stack>
    </fieldset>
  );
}
