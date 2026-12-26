// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Loading,
  Notice,
  NoticeBody,
  NoticeText,
  NoticeTitle,
  Section,
  Stack,
} from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { FormDialog } from '../../../ui/page/dialogs';
import { useSettled } from '../../../ui/settled';
import { useTimeZone } from '../../people';
import { ParameterFields, initialValues, problemsByField } from '../parameters';
import { useProblemText } from '../problems';
import type { Applied, Template } from '../queries';
import { useTemplateTexts } from '../texts';
import { type Update, type UpdatePart, useUpdateApplied, useUpdatePreview } from './queries';
import { UpdateParts } from './UpdateParts';

/** The applied template's version beside its template's now, and the
 * update, which shows every part before it writes any. */
export function UpdateApplied({ applied, template }: { applied: Applied; template: Template }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const newer = template.version > applied.templateVersion;
  return (
    <Section title={t('templates.update.title')} heading={3}>
      <Stack gap={8}>
        <p>
          {t(newer ? 'templates.update.newer' : 'templates.update.current', {
            version: template.version,
          })}
        </p>
        <div>
          <Button
            type="button"
            variant={newer ? 'primary' : 'secondary'}
            onClick={() => {
              setOpen(true);
            }}
          >
            {t(newer ? 'templates.update.open' : 'templates.update.compare')}
          </Button>
        </div>
        {open && (
          <UpdateDialog
            applied={applied}
            template={template}
            onClose={() => {
              setOpen(false);
            }}
          />
        )}
      </Stack>
    </Section>
  );
}

function UpdateDialog({
  applied,
  template,
  onClose,
}: {
  applied: Applied;
  template: Template;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const texts = useTemplateTexts()(template.definition.texts);
  const { asked, values, setValues, chosen, setChosen, body, preview, current } = useUpdateRequest(
    applied,
    template,
  );
  const update = useUpdateApplied(applied, template);
  const problems = problemsByField(preview.data?.problems ?? [], useProblemText());
  const writes = current?.parts.some((p) => p.writes) ?? false;
  const newer = template.version > applied.templateVersion;
  return (
    <FormDialog
      size="lg"
      eyebrow={t('templates.applied.eyebrow')}
      title={t('templates.update.dialog', { title: texts.title })}
      lede={t('templates.update.lede')}
      submitLabel={t('templates.update.submit')}
      pending={update.isPending}
      canSubmit={current?.applicable === true && (writes || newer)}
      onSubmit={() => {
        if (current) update.mutate({ body, preview: current }, { onSuccess: onClose });
      }}
      onClose={onClose}
    >
      {asked.length > 0 && (
        <Section title={t('templates.update.values')} heading={3}>
          <Stack variant="form">
            <ParameterFields
              parameters={asked}
              labels={texts.parameters ?? {}}
              values={values}
              problems={problems}
              onChange={setValues}
            />
          </Stack>
        </Section>
      )}
      {preview.data ? (
        <>
          <Verdict applicable={preview.data.applicable} writes={writes} known={!!current} />
          <UpdateParts
            parts={preview.data.parts}
            chosen={chosen}
            onChoose={(part, on) => {
              setChosen((c) => choose(c, part, on));
            }}
          />
        </>
      ) : (
        !preview.error && <Loading label={t('templates.preview.updating')} />
      )}
      <ErrorText error={preview.error} />
      <ErrorText error={update.error} conflict={t('templates.update.conflict')} />
    </FormDialog>
  );
}

type Chosen = Required<Pick<Update, 'overwrite' | 'restore'>>;

function choose(c: Chosen, part: UpdatePart, on: boolean): Chosen {
  const list = part.state === 'gone' ? 'restore' : 'overwrite';
  const others = c[list].filter((id) => id !== part.id);
  return { ...c, [list]: on && part.id ? [...others, part.id] : others };
}

/** The ticks whose part is still in the state they were set for: someone
 * may have put it back or removed it since, and the server refuses to
 * overwrite or restore what no longer needs it. While a value is missing
 * no part is known, and the ticks wait. */
function stillHolds(c: Chosen, parts: readonly UpdatePart[]): Chosen {
  if (parts.length === 0) return c;
  const are = (state: UpdatePart['state']) => (id: string) =>
    parts.some((p) => p.id === id && p.state === state);
  return { overwrite: c.overwrite.filter(are('edited')), restore: c.restore.filter(are('gone')) };
}

/** The values the new version asks for, the parts the person takes from
 * the template anyway, and the preview of both: `current` while it shows
 * them as they are. */
function useUpdateRequest(applied: Applied, template: Template) {
  const zone = useTimeZone();
  // Only what the applied template has no value for may be sent.
  const base = useUpdatePreview(applied.id, {});
  const missing = base.data?.problems ?? [];
  const names = [...problemsByField(missing, (p) => p.code).keys()];
  const parameters = template.definition.parameters ?? [];
  const asked = parameters.filter((p) => names.includes(p.name));
  const [typed, setValues] = useState<Record<string, unknown>>({});
  const [ticked, setChosen] = useState<Chosen>({ overwrite: [], restore: [] });
  const chosen = stillHolds(ticked, base.data?.parts ?? []);
  const filled = { ...initialValues(asked, zone), ...typed };
  const values = Object.fromEntries(asked.map((p) => [p.name, filled[p.name]]));
  const body: Update = {
    ...(asked.length > 0 ? { values } : {}),
    ...(chosen.overwrite.length > 0 ? { overwrite: chosen.overwrite } : {}),
    ...(chosen.restore.length > 0 ? { restore: chosen.restore } : {}),
  };
  const text = JSON.stringify(body);
  const settled = useSettled(text);
  const preview = useUpdatePreview(applied.id, JSON.parse(settled) as Update);
  const current = !preview.isPlaceholderData && settled === text ? preview.data : undefined;
  return { asked, values, setValues, chosen, setChosen, body, preview, current };
}

function Verdict({
  applicable,
  writes,
  known,
}: {
  applicable: boolean;
  writes: boolean;
  known: boolean;
}) {
  const { t } = useTranslation();
  const text = !known ? 'updating' : !applicable ? 'refused' : writes ? 'ready' : 'nothing';
  return (
    <div role="status">
      <Notice tone={text === 'refused' ? 'danger' : 'neutral'}>
        <NoticeText>
          <NoticeTitle>{t(`templates.update.${text}`)}</NoticeTitle>
          {text === 'ready' && <NoticeBody>{t('templates.update.readyBody')}</NoticeBody>}
        </NoticeText>
      </Notice>
    </div>
  );
}
