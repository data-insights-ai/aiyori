// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Loading,
  Notice,
  NoticeText,
  NoticeTitle,
  Section,
  Split,
  SplitAside,
  SplitMain,
  Stack,
} from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { FormDialog, SideDialog } from '../../../ui/page/dialogs';
import { useSettled } from '../../../ui/settled';
import { firstModel, useAssistantModels } from '../../assistant';
import { useMe } from '../../identity';
import { useTimeZone } from '../../people';
import { AppliedGuests, AppliedParts } from '../applied';
import {
  type Application,
  type ChannelGuests,
  type Preview,
  type Template,
  guestsOf,
  useApply,
  useInviteGuests,
  usePreview,
  useTemplate,
} from '../queries';
import { useTemplateTexts } from '../texts';
import { AssistantChoiceFields } from './AssistantChoiceFields';
import { ParameterFields } from './ParameterFields';
import { PreviewParts } from './PreviewParts';
import {
  type AssistantDraft,
  assistantChoice,
  initialValues,
  problemsByField,
  useProblemText,
} from './values';

/** A template opened from the gallery: its form beside what applying
 * would create, then what it created. */
export function ApplyDialog({ templateId, onClose }: { templateId: string; onClose: () => void }) {
  const { t } = useTranslation();
  const template = useTemplate(templateId);
  if (template.data) return <ApplyForm template={template.data} onClose={onClose} />;
  return (
    <SideDialog eyebrow={t('templates.eyebrow')} title={t('templates.loading')} onClose={onClose}>
      {template.error ? (
        <ErrorText error={template.error} />
      ) : (
        <Loading label={t('templates.loading')} />
      )}
    </SideDialog>
  );
}

/**
 * The parameter form, with the assistant to use, beside the preview of
 * what applying creates (previewAgentTemplate), made again once the
 * values settle. Apply is open while the preview shows the values as
 * they are and no part is refused; it names the version and the skills'
 * digests that preview showed, so a template changed since is refused.
 */
function ApplyForm({ template, onClose }: { template: Template; onClose: () => void }) {
  const { t } = useTranslation();
  const texts = useTemplateTexts()(template.definition.texts);
  const parameters = template.definition.parameters ?? [];
  const admin = useMe().data?.role === 'admin';
  const { values, setValues, assistant, setDraft, body, preview, current } =
    useApplication(template);
  const apply = useApply(parameters);
  const invite = useInviteGuests();
  // Whom the template was applied with, as its preview listed them.
  const [guests, setGuests] = useState<ChannelGuests[]>([]);
  const problemText = useProblemText();
  const problems = problemsByField(preview.data?.problems ?? [], problemText);
  return (
    <FormDialog
      size="lg"
      eyebrow={t('templates.eyebrow')}
      title={texts.title}
      lede={texts.summary}
      submitLabel={t('templates.apply.submit')}
      pending={apply.isPending}
      canSubmit={current?.applicable === true}
      onSubmit={() => {
        if (!current) return;
        const channels = guestsOf(current);
        const invites = channels.length > 0 && current.parts.some((p) => p.channel?.invites);
        setGuests(channels);
        apply.mutate(withPreview(body, current), {
          // Last, once every part is there: an invitation gives access.
          onSuccess: (applied) => {
            if (invites) invite.mutate({ id: applied.id, channels });
          },
        });
      }}
      onClose={onClose}
      done={apply.data && <Applied applied={apply.data} guests={guests} invite={invite} />}
    >
      <Split variant="preview">
        <SplitMain>
          <Stack variant="form">
            <AssistantChoiceFields
              draft={assistant}
              admin={admin}
              problem={(problems.get('agent') ?? []).join(' ')}
              onChange={(change) => {
                setDraft((d) => ({ ...d, ...change }));
              }}
            />
            <ParameterFields
              parameters={parameters}
              labels={texts.parameters ?? {}}
              values={values}
              problems={problems}
              onChange={(name, value) => {
                setValues((v) => ({ ...v, [name]: value }));
              }}
            />
          </Stack>
        </SplitMain>
        <SplitAside label={t('templates.preview.title')}>
          <PreviewColumn
            preview={preview.data}
            pending={current === undefined}
            error={preview.error}
          />
        </SplitAside>
      </Split>
      <ErrorText error={apply.error} />
    </FormDialog>
  );
}

/** The values and the assistant as the person sets them, the body they
 * make, its preview once the models are known, and that preview while it
 * shows the body as it is (`current`). */
function useApplication(template: Template) {
  const zone = useTimeZone();
  const models = useAssistantModels();
  const [values, setValues] = useState(() =>
    initialValues(template.definition.parameters ?? [], zone),
  );
  const [draft, setDraft] = useState<AssistantDraft>({
    mode: 'me',
    provider: '',
    model: '',
    agentId: '',
  });
  // A new assistant starts with the first model that has a key.
  const assistant = draft.provider ? draft : { ...draft, ...firstModel(models.data?.items ?? []) };
  const body: Application = {
    templateId: template.id,
    values,
    agent: assistantChoice(assistant),
  };
  const typed = JSON.stringify(body);
  const settled = useSettled(typed);
  const preview = usePreview(models.data ? (JSON.parse(settled) as Application) : undefined);
  const current = !preview.isPlaceholderData && settled === typed ? preview.data : undefined;
  return { values, setValues, assistant, setDraft, body, preview, current };
}

/** The body applying sends: the version and skill digests the preview
 * showed. */
function withPreview(body: Application, preview: Preview): Application {
  const skillDigests = preview.parts.flatMap((p) =>
    p.skill ? [{ part: p.part, digest: p.skill.digest }] : [],
  );
  return {
    ...body,
    templateVersion: preview.templateVersion,
    ...(skillDigests.length > 0 ? { skillDigests } : {}),
  };
}

function PreviewColumn({
  preview,
  pending,
  error,
}: {
  preview: Preview | undefined;
  pending: boolean;
  error: Error | null;
}) {
  const { t } = useTranslation();
  return (
    <Section title={t('templates.preview.title')} heading={3}>
      <ErrorText error={error} />
      {/* Polite, so the new state is heard once the values settle. */}
      <p role="status" className="template-preview-state">
        {pending
          ? t('templates.preview.updating')
          : preview && preview.problems.length > 0
            ? t('templates.preview.incomplete')
            : preview && !preview.applicable
              ? t('templates.preview.refused')
              : t('templates.preview.ready')}
      </p>
      {preview && preview.parts.length > 0 && <PreviewParts preview={preview} />}
    </Section>
  );
}

function Applied({
  applied,
  guests,
  invite,
}: {
  applied: NonNullable<ReturnType<typeof useApply>['data']>;
  guests: ChannelGuests[];
  invite: ReturnType<typeof useInviteGuests>;
}) {
  const { t } = useTranslation();
  return (
    <Stack gap={16}>
      <Notice tone="ok">
        <NoticeText>
          <NoticeTitle>{t('templates.apply.done')}</NoticeTitle>
        </NoticeText>
      </Notice>
      <AppliedParts applied={applied} />
      <AppliedGuests
        guests={guests}
        invites={invite.data}
        pending={invite.isPending}
        error={invite.error}
      />
    </Stack>
  );
}
