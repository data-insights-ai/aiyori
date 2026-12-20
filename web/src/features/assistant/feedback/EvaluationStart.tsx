// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Select, TextArea } from '@data-insights-ai/ui';
import { type ReactNode, useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { FormDialog } from '../../../ui/page/dialogs';
import { ErrorText } from '../../../ui/ErrorText';
import {
  type EvaluationRequest,
  type EvaluationSet,
  useAssistantVersions,
  useEvaluationAction,
} from './feedbackQueries';
import type { Assistant } from '..';

type Model = components['schemas']['AssistantModel'];

const candidate = 'candidate';

/** New instructions not saved yet, starting from the current settings. */
interface Candidate {
  model: string;
  instructions: string;
}

/** Compares two versions on a set: a saved one (first side) with another
 * one or a candidate that starts from the current settings. */
export function StartAgentEvaluation({
  assistant,
  models,
  set,
  onClose,
}: {
  assistant: Assistant;
  models: Model[];
  set: EvaluationSet;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const versions = useAssistantVersions(assistant.id).data?.versions ?? [];
  const start = useEvaluationAction(assistant.id);
  const [first, setFirst] = useState(String(assistant.version));
  const [second, setSecond] = useState(candidate);
  const [draft, setDraft] = useState<Candidate>({
    model: `${assistant.provider}/${assistant.model}`,
    instructions: assistant.instructions,
  });
  const id = `evaluation-start-${assistant.id}`;
  const options = versions.map((v) => (
    <option key={v.version} value={String(v.version)}>
      {t('assistants.evaluations.versionOption', { version: v.version, model: v.model })}
    </option>
  ));
  return (
    <FormDialog
      title={t('assistants.evaluations.compareOn', { name: set.name })}
      lede={t('assistants.evaluations.paid')}
      submitLabel={t('assistants.evaluations.start')}
      pending={start.isPending}
      onClose={onClose}
      onSubmit={() => {
        start.mutate(
          { setId: set.id, sides: [sideOf(first, draft), sideOf(second, draft)] },
          { onSuccess: onClose },
        );
      }}
    >
      <Pick
        id={`${id}-first`}
        label={t('assistants.evaluations.first')}
        value={first}
        onChange={setFirst}
      >
        {options}
      </Pick>
      <Pick
        id={`${id}-second`}
        label={t('assistants.evaluations.second')}
        value={second}
        onChange={setSecond}
      >
        <option value={candidate}>{t('assistants.evaluations.candidate')}</option>
        {options}
      </Pick>
      {second === candidate && (
        <CandidateFields id={id} models={models} draft={draft} onChange={setDraft} />
      )}
      <StartError error={start.error} />
    </FormDialog>
  );
}

/** Why a comparison did not start: an invalid choice, one still running
 * (409) or the hourly limit of comparisons (429). */
function StartError({ error }: { error: Error | null }) {
  const { t } = useTranslation();
  return (
    <ErrorText
      error={error}
      invalid={t('assistants.evaluations.invalidStart')}
      conflict={t('assistants.evaluations.busy')}
      limited={t('assistants.evaluations.limited')}
    />
  );
}

/** A required choice of the comparison. */
function Pick({
  id,
  label,
  value,
  onChange,
  children,
}: {
  id: string;
  label: string;
  value: string;
  onChange: (value: string) => void;
  children: ReactNode;
}) {
  return (
    <Select
      id={id}
      label={label}
      value={value}
      onChange={(e) => {
        onChange(e.target.value);
      }}
      required
    >
      {children}
    </Select>
  );
}

/** A side as the API takes it: a saved version, or the candidate. */
function sideOf(value: string, draft: Candidate): EvaluationRequest['sides'][number] {
  if (value !== candidate) return { version: Number(value) };
  const [provider = '', ...rest] = draft.model.split('/');
  return { candidate: { provider, model: rest.join('/'), instructions: draft.instructions } };
}

/** The candidate's model and instructions. */
function CandidateFields({
  id,
  models,
  draft,
  onChange,
}: {
  id: string;
  models: Model[];
  draft: Candidate;
  onChange: (draft: Candidate) => void;
}) {
  const { t } = useTranslation();
  return (
    <>
      <Select
        id={`${id}-model`}
        label={t('assistants.form.model')}
        value={draft.model}
        onChange={(e) => {
          onChange({ ...draft, model: e.target.value });
        }}
        required
      >
        {models.map((m) => (
          <option key={`${m.provider}/${m.id}`} value={`${m.provider}/${m.id}`}>
            {`${m.provider} · ${m.label}`}
          </option>
        ))}
      </Select>
      <TextArea
        id={`${id}-instructions`}
        label={t('assistants.form.instructions')}
        value={draft.instructions}
        onChange={(e) => {
          onChange({ ...draft, instructions: e.target.value });
        }}
        rows={5}
        maxLength={20000}
      />
    </>
  );
}
