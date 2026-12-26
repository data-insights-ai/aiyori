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
import { useProblemText } from '../problems';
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
  useViewer,
} from '../queries';
import { useTemplateTexts } from '../texts';
import {
  ParameterFields,
  agentProblems,
  initialValues,
  problemsByField,
  valueProblems,
} from '../parameters';
import { PreviewParts } from '../preview';
import { AssistantChoiceFields } from './AssistantChoiceFields';
import { type AssistantDraft, assistantChoice } from './assistantDraft';
import { TemplateActions } from './TemplateActions';

/** A template opened from the gallery: its form beside what applying
 * would create, then what it created. */
export function ApplyDialog({
  templateId,
  onManage,
  onClose,
}: {
  templateId: string;
  /** Opens the written template to change or delete it. */
  onManage: () => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const template = useTemplate(templateId);
  if (template.data)
    return <ApplyForm template={template.data} onManage={onManage} onClose={onClose} />;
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
 * values settle and none has a problem the form finds itself. Apply is open while the preview shows the values as
 * they are and no part is refused; it names the version and the skills'
 * digests that preview showed, so a template changed since is refused.
 */
function ApplyForm({
  template,
  onManage,
  onClose,
}: {
  template: Template;
  onManage: () => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const texts = useTemplateTexts()(template.definition.texts);
  const parameters = template.definition.parameters ?? [];
  const mayApply = useViewer()?.mayApply !== false;
  const application = useApplication(template);
  const { body, problems, preview, current } = application;
  const apply = useApply(parameters);
  const invite = useInviteGuests();
  // Whom the template was applied with, as its preview listed them.
  const [guests, setGuests] = useState<ChannelGuests[]>([]);
  return (
    <FormDialog
      size="lg"
      eyebrow={t('templates.eyebrow')}
      title={texts.title}
      lede={texts.summary}
      submitLabel={t('templates.apply.submit')}
      pending={apply.isPending}
      canSubmit={mayApply && current?.applicable === true}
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
      <TemplateActions template={template} onManage={onManage} />
      {!mayApply && (
        <Notice variant="line">
          <NoticeTitle>{t('templates.apply.adminsAlone')}</NoticeTitle>
        </Notice>
      )}
      <Split variant="preview">
        <SplitMain>
          <Fields template={template} application={application} />
        </SplitMain>
        <SplitAside label={t('templates.preview.title')}>
          <PreviewColumn
            preview={problems.length > 0 ? undefined : preview.data}
            incomplete={problems.length > 0}
            pending={current === undefined}
            error={preview.error}
          />
        </SplitAside>
      </Split>
      <ErrorText error={apply.error} />
    </FormDialog>
  );
}

/** The assistant to use and the template's values, each with what is
 * wrong with it. */
function Fields({
  template,
  application: { values, setValues, assistant, setDraft, problems: found, preview },
}: {
  template: Template;
  application: ReturnType<typeof useApplication>;
}) {
  const texts = useTemplateTexts()(template.definition.texts);
  const admin = useMe().data?.role === 'admin';
  const problems = problemsByField(
    found.length > 0 ? found : (preview.data?.problems ?? []),
    useProblemText(),
  );
  return (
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
        parameters={template.definition.parameters ?? []}
        labels={texts.parameters ?? {}}
        values={values}
        problems={problems}
        onChange={setValues}
      />
    </Stack>
  );
}

/** The values and the assistant as the person sets them, the body they
 * make, what is wrong with it (`problems`), its preview once the models are
 * known and nothing is wrong, and that preview while it shows the body as
 * it is (`current`). */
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
  const problems = [
    // Until the models are known no agent can be chosen.
    ...(models.data ? agentProblems(body.agent) : []),
    ...valueProblems(template.definition.parameters ?? [], values),
  ];
  // Empty while there is nothing to preview.
  const typed = models.data && problems.length === 0 ? JSON.stringify(body) : '';
  const settled = useSettled(typed);
  const preview = usePreview(settled ? (JSON.parse(settled) as Application) : undefined);
  const current =
    typed && !preview.isPlaceholderData && settled === typed ? preview.data : undefined;
  return { values, setValues, assistant, setDraft, body, problems, preview, current };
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
  incomplete,
  pending,
  error,
}: {
  preview: Preview | undefined;
  /** A field says what is wrong with its value. */
  incomplete: boolean;
  pending: boolean;
  error: Error | null;
}) {
  const { t } = useTranslation();
  return (
    <Section title={t('templates.preview.title')} heading={3}>
      <ErrorText error={error} />
      {/* Polite, so the new state is heard once the values settle. */}
      <p role="status" className="template-preview-state">
        {incomplete || (!pending && preview && preview.problems.length > 0)
          ? t('templates.preview.incomplete')
          : pending
            ? t('templates.preview.updating')
            : preview && !preview.applicable
              ? t('templates.preview.refused')
              : t('templates.preview.ready')}
      </p>
      {preview && preview.parts.length > 0 && <PreviewParts parts={preview.parts} />}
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
