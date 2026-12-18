// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { RecordCard, RecordDetail, RecordStatus, Stack, StatusPill } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { useAssistants } from '../../assistant';
import { useChannelLabel } from '../../chat/channels';
import { useMe } from '../../identity';
import { type Applied, useTemplate } from '../queries';

type Part = Applied['parts'][number];

/**
 * What applying created or used, part by part: the assistant by name, the
 * channel the assistant joined, each workflow and skill by the template's
 * name for it; a part that existed already (the assistant chosen, a
 * membership it had) says so, a skill whether it is approved.
 */
export function AppliedParts({ applied }: { applied: Applied }) {
  const { t } = useTranslation();
  const name = usePartName(applied);
  return (
    <Stack gap={8}>
      {applied.parts.map((p) => (
        <RecordCard key={`${String(p.part)}-${p.id}`} layout="row" title={name(p)} heading={false}>
          <RecordDetail>{t(`templates.applied.kind.${p.kind}`)}</RecordDetail>
          <RecordStatus>
            <PartState part={p} />
          </RecordStatus>
        </RecordCard>
      ))}
    </Stack>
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
    if (p.kind === 'assistant')
      return (
        assistants.find((a) => a.id === p.id)?.displayName ?? t('templates.applied.anAssistant')
      );
    if (p.kind === 'membership') return channel(p.id);
    const named = parts[p.part];
    const skill = named?.files?.find((f) => f.path.endsWith('SKILL.md'))?.path.split('/')[0];
    return named?.name ?? skill ?? t(`templates.applied.kind.${p.kind}`);
  };
}
