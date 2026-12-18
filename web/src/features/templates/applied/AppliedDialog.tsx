// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Fact, FactList, Section, Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { SideDialog } from '../../../ui/page/dialogs';
import { useChannelLabel } from '../../chat/channels';
import { useMe } from '../../identity';
import { usePersonLookup } from '../../people/directory';
import { useListTime } from '../../people/preferences';
import { type Applied, type Parameter, useTemplate } from '../queries';
import { useTemplateTexts } from '../texts';
import { AppliedParts } from './AppliedParts';
import '../templates.css';

/**
 * An applied template opened from its row: which template and version,
 * when and by whom, whose it is, the values it was applied with, what
 * each part created, and its removal.
 */
export function AppliedDialog({ applied, onClose }: { applied: Applied; onClose: () => void }) {
  const { t } = useTranslation();
  const template = useTemplate(applied.templateId).data;
  const texts = useTemplateTexts();
  const title = template ? texts(template.definition.texts).title : applied.templateId;
  const labels = template ? (texts(template.definition.texts).parameters ?? {}) : {};
  const when = useListTime();
  const person = usePersonLookup();
  const value = useValueText();
  const parameters = template?.definition.parameters ?? [];
  return (
    <SideDialog
      size="lg"
      eyebrow={t('templates.applied.eyebrow')}
      title={title}
      lede={t('templates.applied.lede', { version: applied.templateVersion })}
      onClose={onClose}
    >
      <Stack gap={24}>
        <FactList layout="columns">
          <Fact label={t('templates.applied.at')}>{when(applied.appliedAt)}</Fact>
          <Fact label={t('templates.applied.by')}>
            {applied.appliedBy
              ? (person(applied.appliedBy)?.displayName ?? t('templates.applied.someone'))
              : t('templates.applied.deleted')}
          </Fact>
          <Fact label={t('templates.applied.owner')}>
            {t(applied.ownerId ? 'templates.applied.person' : 'templates.applied.organization')}
          </Fact>
        </FactList>
        {parameters.length > 0 && (
          <Section title={t('templates.applied.values')} heading={3}>
            <FactList layout="rows">
              {parameters.map((p) => (
                <Fact key={p.name} label={labels[p.name] ?? p.name}>
                  <span className="template-text">{value(p, applied.values[p.name])}</span>
                </Fact>
              ))}
            </FactList>
          </Section>
        )}
        <Section title={t('templates.applied.parts')} heading={3}>
          <AppliedParts applied={applied} />
        </Section>
      </Stack>
    </SideDialog>
  );
}

/** A value as words: channels and people by name, a list joined. */
function useValueText() {
  const { t } = useTranslation();
  const channel = useChannelLabel(useMe().data?.id ?? '');
  const person = usePersonLookup();
  return (p: Parameter, v: unknown): string => {
    const items = (Array.isArray(v) ? v : [v]).filter(
      (x): x is string => typeof x === 'string' && x !== '',
    );
    // Of addresses the applied template keeps the invitations, never the
    // addresses (ADR 0039, "Applied templates").
    if (p.type === 'addresses') return t('templates.applied.invitations', { count: items.length });
    const named = items.map((x) => {
      if (p.type === 'channel' || p.type === 'channels') return channel(x);
      if (p.type === 'person' || p.type === 'people')
        return person(x)?.displayName ?? t('templates.applied.someone');
      if (p.type === 'weekdays') return t(`workflows.choice.weekdays.${x}`);
      return x;
    });
    return named.length > 0 ? named.join(', ') : t('templates.applied.noValue');
  };
}
