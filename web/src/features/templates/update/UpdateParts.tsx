// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Checkbox,
  Disclosure,
  Fact,
  FactList,
  RecordCard,
  RecordStatus,
  Section,
  Stack,
  StatusPill,
} from '@data-insights-ai/ui';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import { useAssistants } from '../../assistant';
import { useChannelLabel } from '../../chat/channels';
import { useMe } from '../../identity';
import { PreviewParts } from '../preview';
import type { PartContent, UpdatePart } from './queries';
import '../templates.css';

const tone = {
  same: 'neutral',
  changed: 'ok',
  edited: 'warn',
  added: 'ok',
  removed: 'warn',
  removedUnused: 'warn',
  disabled: 'warn',
  stays: 'neutral',
  gone: 'neutral',
  hidden: 'neutral',
} as const;

const quiet: readonly UpdatePart['state'][] = ['same', 'removed', 'hidden'];

/** What becomes of a part the new version does not have, as removing the
 * applied template does it but for a channel, which stays. */
function leaving({ writes, after }: UpdatePart) {
  if (!writes || after.kind === 'channel') return 'stays';
  if (after.kind === 'document' || after.kind === 'dataset') return 'removedUnused';
  return after.kind === 'agent' ? 'disabled' : 'removed';
}

function State({ part }: { part: UpdatePart }) {
  const { t } = useTranslation();
  const what = part.state === 'removed' ? leaving(part) : part.state;
  return <StatusPill tone={tone[what]}>{t(`templates.update.state.${what}`)}</StatusPill>;
}

/**
 * Each part as updating would leave it. First what the new version
 * writes, or could: what it says now beside what it would say, and for one
 * somebody edited or removed the choice to take the template's anyway.
 * Then what stays or goes, by name alone.
 */
export function UpdateParts({
  parts,
  chosen,
  onChoose,
}: {
  parts: readonly UpdatePart[];
  chosen: { overwrite: readonly string[]; restore: readonly string[] };
  onChoose: (part: UpdatePart, on: boolean) => void;
}) {
  const { t } = useTranslation();
  const told = parts.filter((p) => !quiet.includes(p.state));
  const rest = parts.filter((p) => quiet.includes(p.state));
  const name = usePartName();
  return (
    <Stack gap={24}>
      {told.length > 0 && (
        <PreviewParts
          parts={told.map((p) => p.after)}
          status={(i) => {
            const part = told[i];
            return (
              part && (
                <Stack gap={8}>
                  <div>
                    <State part={part} />
                  </div>
                  <Choice
                    part={part}
                    checked={(part.state === 'gone' ? chosen.restore : chosen.overwrite).includes(
                      part.id ?? '',
                    )}
                    onChange={(on) => {
                      onChoose(part, on);
                    }}
                  />
                  {part.now && <Now content={part.now} />}
                </Stack>
              )
            );
          }}
        />
      )}
      {rest.length > 0 && (
        <Section title={t('templates.update.rest')} heading={4}>
          <Stack gap={8}>
            {rest.map((p, i) => (
              <RecordCard key={p.id ?? String(i)} layout="row" title={name(p)} heading={false}>
                <RecordStatus>
                  <State part={p} />
                </RecordStatus>
              </RecordCard>
            ))}
          </Stack>
        </Section>
      )}
    </Stack>
  );
}

/** Whether the update writes a part somebody edited, or creates one
 * somebody removed; an archived channel comes back by opening it. */
function Choice({
  part,
  checked,
  onChange,
}: {
  part: UpdatePart;
  checked: boolean;
  onChange: (on: boolean) => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const what =
    part.state === 'edited'
      ? 'overwrite'
      : part.state === 'gone' && part.after.kind !== 'channel'
        ? 'restore'
        : undefined;
  if (!what) return null;
  return (
    <Checkbox
      id={id}
      label={t(`templates.update.${what}`)}
      checked={checked}
      onChange={(e) => {
        onChange(e.target.checked);
      }}
    />
  );
}

/** What a part says now, in its own fields. */
function Now({ content }: { content: PartContent }) {
  const { t } = useTranslation();
  const texts = [
    [t('templates.written.field.name'), content.name],
    [t('templates.written.field.title'), content.title],
    [t('templates.written.field.topic'), content.topic],
    [t('templates.preview.instructions'), content.instructions],
    [t('templates.written.field.markdown'), content.markdown],
    [t('templates.update.columns'), content.columns?.map((c) => c.name).join(', ')],
    [
      t('templates.applied.kind.workflow'),
      content.definition && JSON.stringify(content.definition, null, 2),
    ],
    ...(content.files ?? []).map((f) => [f.path, f.content] as const),
  ] as const;
  return (
    <Disclosure title={t('templates.update.now')} headingLevel={5}>
      <FactList layout="rows">
        {texts.map(([label, text]) =>
          text ? (
            <Fact key={label} label={label}>
              <span className="template-text">{text}</span>
            </Fact>
          ) : null,
        )}
      </FactList>
    </Disclosure>
  );
}

/** A part's name: an assistant's and a channel's as they are now, else
 * its kind and the template's name for it. */
function usePartName() {
  const { t } = useTranslation();
  const assistants = useAssistants().data ?? [];
  const channel = useChannelLabel(useMe().data?.id ?? '');
  return ({ id, after }: UpdatePart) => {
    const kind = t(`templates.applied.kind.${after.kind}`);
    if (id && (after.kind === 'membership' || after.kind === 'channel'))
      return `${kind} · ${channel(id)}`;
    const named =
      assistants.find((a) => a.id === id)?.displayName ??
      after.workflow?.name ??
      after.dataSet?.name ??
      after.document?.title;
    return named ? `${kind} · ${named}` : kind;
  };
}
