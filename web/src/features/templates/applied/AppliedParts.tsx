// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { RecordCard, RecordDetail, RecordStatus, Stack, StatusPill } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { entryOf } from '../../../i18n/i18n';
import { useAssistants } from '../../assistant';
import { useChannelLabel } from '../../chat/channels';
import { useMe } from '../../identity';
import { type Applied, type Removal, useTemplate } from '../queries';

type Part = Applied['parts'][number];

/**
 * What applying created or used, part by part: the new channel, the
 * assistant by name, the channel the assistant joined, each data set, workflow, skill
 * and document by the template's name for it; a part that existed already (the assistant chosen, a
 * membership it had) says so, a skill whether it is approved. Once the
 * applied template is removed (`removal`), each part says what became of
 * it instead.
 */
export function AppliedParts({ applied, removal }: { applied: Applied; removal?: Removal }) {
  const { t } = useTranslation();
  const name = usePartName(applied);
  const outcome = (p: Part) =>
    removal?.parts.find((r) => r.part === p.part && r.id === p.id)?.outcome;
  return (
    <Stack gap={8}>
      {applied.parts.map((p) => {
        const gone = outcome(p);
        return (
          <RecordCard
            key={`${String(p.part)}-${p.id}`}
            layout="row"
            title={name(p)}
            heading={false}
          >
            <RecordDetail>{t(`templates.applied.kind.${p.kind}`)}</RecordDetail>
            <RecordStatus>
              {gone ? <Outcome outcome={gone} /> : <PartState part={p} />}
            </RecordStatus>
          </RecordCard>
        );
      })}
    </Stack>
  );
}

const outcomeTone = {
  removed: 'ok',
  disabled: 'ok',
  archived: 'ok',
  gone: 'neutral',
  kept: 'neutral',
} as const;

/** What removing did to a part; one this release does not know shows as
 * itself. */
function Outcome({ outcome }: { outcome: string }) {
  const { t } = useTranslation();
  return (
    <StatusPill tone={entryOf(outcomeTone, outcome) ?? 'neutral'}>
      {t(`templates.removal.outcome.${outcome}`)}
    </StatusPill>
  );
}

function PartState({ part }: { part: Part }) {
  const { t } = useTranslation();
  if (part.kind === 'skill')
    return part.approved ? (
      <StatusPill tone="ok">{t('templates.applied.approved')}</StatusPill>
    ) : (
      <StatusPill tone="warn">{t('templates.applied.waits')}</StatusPill>
    );
  return part.created ? (
    <StatusPill tone="ok">{t('templates.applied.created')}</StatusPill>
  ) : (
    <StatusPill tone="neutral">{t('templates.applied.existed')}</StatusPill>
  );
}

/** A part's name: an assistant's and a channel's as they are now, a
 * workflow's and a skill's as the template names them. */
function usePartName(applied: Applied) {
  const { t } = useTranslation();
  const assistants = useAssistants().data ?? [];
  const channel = useChannelLabel(useMe().data?.id ?? '');
  const parts = useTemplate(applied.templateId).data?.definition.parts ?? [];
  return (p: Part) => {
    if (p.kind === 'agent')
      return assistants.find((a) => a.id === p.id)?.displayName ?? t('templates.applied.anAgent');
    if (p.kind === 'membership' || p.kind === 'channel') return channel(p.id);
    // The template may have moved on since: a part of another kind there is
    // not the one applied.
    const named = parts[p.part]?.kind === p.kind ? parts[p.part] : undefined;
    if (named?.section) return t(`templates.section.${named.section}`);
    return templateName(named, applied.values) ?? t(`templates.applied.kind.${p.kind}`);
  };
}

/** The template's name for a part, with the applied values in it: a
 * document's title, a skill's folder. */
function templateName(
  part: components['schemas']['AgentTemplatePart'] | undefined,
  values: Applied['values'],
): string | undefined {
  const skill = part?.files?.find((f) => f.path.endsWith('SKILL.md'))?.path.split('/')[0];
  const name = part?.title ?? part?.name ?? skill;
  return name?.replace(/\{\{params\.(\w+)\}\}/g, (all, param: string) => {
    const value: unknown = values[param];
    return typeof value === 'string' ? value : all;
  });
}
