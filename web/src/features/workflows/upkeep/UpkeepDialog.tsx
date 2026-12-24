// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Select } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { FormDialog } from '../../../ui/page/dialogs';
import { useAssistants } from '../../assistant';
import { NumberField } from '../../workspace/settings';
import type { Workflow } from '../queries';
import { useSetChannelUpkeep } from './queries';

/** The trigger's numbers with the server's defaults and bounds. */
const numbers = {
  quietMinutes: { usual: 10, max: 1440 },
  minMessages: { usual: 5, max: 100 },
  maxWaitMinutes: { usual: 120, max: 10080 },
} as const;
type NumberName = keyof typeof numbers;
const names = Object.keys(numbers) as NumberName[];

type Draft = Record<NumberName | 'agentId', string>;

/** The settings of the upkeep there is, or the usual ones. */
function draftOf(upkeep: Workflow | undefined): Draft {
  const { trigger, steps } = upkeep?.definition ?? {};
  const agent = steps?.[0]?.agentId;
  const draft = { agentId: typeof agent === 'string' ? agent : '' } as Draft;
  for (const n of names) {
    const v = trigger?.[n];
    draft[n] = String(typeof v === 'number' ? v : numbers[n].usual);
  }
  return draft;
}

/** Which assistant keeps the channel's record and document, and when it
 * runs; saving switches the upkeep on. */
export function UpkeepDialog({
  channelId,
  upkeep,
  onClose,
}: {
  channelId: string;
  upkeep: Workflow | undefined;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const save = useSetChannelUpkeep(channelId);
  const [draft, setDraft] = useState(() => draftOf(upkeep));
  const set = (patch: Partial<Draft>) => {
    setDraft((d) => ({ ...d, ...patch }));
  };
  const wrong = (n: NumberName) => {
    const v = Number(draft[n]);
    if (!(v >= 1 && v <= numbers[n].max))
      return t('workflows.upkeep.range', { max: numbers[n].max });
    return n === 'maxWaitMinutes' && v < Number(draft.quietMinutes)
      ? t('workflows.upkeep.waitTooShort')
      : undefined;
  };
  const invalid = names.some((n) => wrong(n) !== undefined);
  return (
    <FormDialog
      title={t('workflows.upkeep.name')}
      submitLabel={t(upkeep?.enabled ? 'workflows.upkeep.save' : 'workflows.upkeep.turnOn')}
      pending={save.isPending}
      onSubmit={() => {
        if (invalid) return;
        save.mutate(
          {
            agentId: draft.agentId,
            quietMinutes: Number(draft.quietMinutes),
            minMessages: Number(draft.minMessages),
            maxWaitMinutes: Number(draft.maxWaitMinutes),
          },
          { onSuccess: onClose },
        );
      }}
      onClose={onClose}
    >
      <p>{t('workflows.upkeep.how')}</p>
      <AgentChoice
        value={draft.agentId}
        onChange={(agentId) => {
          set({ agentId });
        }}
      />
      {names.map((n) => (
        <NumberField
          key={n}
          id={`${id}-${n}`}
          label={t(`workflows.upkeep.${n}`)}
          hint={t(`workflows.upkeep.${n}Hint`)}
          error={wrong(n)}
          required
          value={draft[n]}
          min={1}
          max={numbers[n].max}
          onChange={(v) => {
            set({ [n]: v });
          }}
        />
      ))}
      <ErrorText error={save.error} forbidden={t('workflows.upkeep.forbidden')} />
    </FormDialog>
  );
}

/** The agents that run in Aiyori and are on, and the one chosen. */
function AgentChoice({ value, onChange }: { value: string; onChange: (id: string) => void }) {
  const { t } = useTranslation();
  const assistants = useAssistants();
  const offered = assistants.data?.filter((a) => !a.disabled || a.id === value) ?? [];
  return (
    <Select
      id={useId()}
      label={t('workflows.upkeep.agent')}
      hint={t('workflows.upkeep.agentHint')}
      required
      value={value}
      onChange={(e) => {
        onChange(e.target.value);
      }}
    >
      <option value="">{t('workflows.editor.choose')}</option>
      {offered.map((a) => (
        <option key={a.id} value={a.id}>
          {a.displayName}
        </option>
      ))}
    </Select>
  );
}
