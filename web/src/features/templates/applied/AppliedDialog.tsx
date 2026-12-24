// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  DialogFooter,
  Fact,
  FactList,
  Notice,
  NoticeText,
  NoticeTitle,
  Section,
  Stack,
} from '@data-insights-ai/ui';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { DoneButton, SideDialog } from '../../../ui/page/dialogs';
import { useChannelLabel } from '../../chat/channels';
import { useMe } from '../../identity';
import { usePersonLookup } from '../../people/directory';
import { useListTime } from '../../people/preferences';
import { type Applied, type Parameter, type Removal, useTemplate } from '../queries';
import { useTemplateTexts } from '../texts';
import { AppliedParts } from './AppliedParts';
import { invitationCount } from './invitations';
import { RemoveApplied } from './RemoveApplied';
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
  const value = useValueText();
  const parameters = template?.definition.parameters ?? [];
  // Of addresses the applied template keeps the invitations' ids on the
  // channel's part, never the addresses (docs/explanation/templates.md).
  const invitationsOf = (p: Parameter) =>
    invitationCount(
      applied.parts.filter((x) => template?.definition.parts[x.part]?.guests?.includes(p.name)),
    );
  const [removal, setRemoval] = useState<Removal | undefined>();
  const status = useRef<HTMLDivElement>(null);
  // Once removed, the body holds nothing focusable, so where it scrolls
  // (a phone) the keyboard could not scroll it: the body takes the focus
  // itself until the design system's Dialog does
  // (https://github.com/data-insights-ai/storybook/issues/9).
  useEffect(() => {
    if (removal) status.current?.closest('.di-dialog-body')?.setAttribute('tabindex', '0');
  }, [removal]);
  return (
    <SideDialog
      size="lg"
      eyebrow={t('templates.applied.eyebrow')}
      title={title}
      lede={t('templates.applied.lede', { version: applied.templateVersion })}
      onClose={onClose}
    >
      <Stack gap={24}>
        {/* Said once it is removed; the record stays open with what became
            of each part until the person closes it. */}
        <div role="status" ref={status}>
          {removal && (
            <Notice tone="ok">
              <NoticeText>
                <NoticeTitle>{t('templates.removal.done')}</NoticeTitle>
              </NoticeText>
            </Notice>
          )}
        </div>
        <AppliedFacts applied={applied} />
        {parameters.length > 0 && (
          <Section title={t('templates.applied.values')} heading={3}>
            <FactList layout="rows">
              {parameters.map((p) => (
                <Fact key={p.name} label={labels[p.name] ?? p.name}>
                  <span className="template-text">
                    {value(p, applied.values[p.name], invitationsOf(p))}
                  </span>
                </Fact>
              ))}
            </FactList>
          </Section>
        )}
        <Section
          title={t(removal ? 'templates.removal.parts' : 'templates.applied.parts')}
          heading={3}
        >
          <AppliedParts applied={applied} {...(removal ? { removal } : {})} />
        </Section>
        {!removal && <RemoveApplied applied={applied} onRemoved={setRemoval} />}
      </Stack>
      {removal && (
        <DialogFooter>
          <DoneButton onClose={onClose} />
        </DialogFooter>
      )}
    </SideDialog>
  );
}

/** When, by whom and for whom it was applied. */
function AppliedFacts({ applied }: { applied: Applied }) {
  const { t } = useTranslation();
  const when = useListTime();
  const person = usePersonLookup();
  return (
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
  );
}

/** A value as words: channels and people by name, a list joined, of
 * addresses how many were invited. */
function useValueText() {
  const { t } = useTranslation();
  const channel = useChannelLabel(useMe().data?.id ?? '');
  const person = usePersonLookup();
  return (p: Parameter, v: unknown, invitations: number): string => {
    if (p.type === 'addresses') return t('templates.applied.invitations', { count: invitations });
    const items = (Array.isArray(v) ? v : [v]).filter(
      (x): x is string => typeof x === 'string' && x !== '',
    );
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
