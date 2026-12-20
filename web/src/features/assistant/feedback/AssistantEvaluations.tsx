// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  ConfirmDialog,
  RecordDetail,
  Stack,
  TextArea,
  TextField,
} from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { Collection, RecordRow, useCreating, useOpened } from '../../../ui/lists/collection';
import { DangerPanel, FormDialog, SideDialog } from '../../../ui/page/dialogs';
import { SettingsSection } from '../../../ui/page/settings';
import { ErrorText } from '../../../ui/ErrorText';
import { EvaluationList } from './EvaluationList';
import { StartAgentEvaluation } from './EvaluationStart';
import { type EvaluationSet, useEvaluationSets, useSaveEvaluationSet } from './feedbackQueries';
import type { Assistant } from '..';

type Model = components['schemas']['AssistantModel'];

/** An assistant's sets of example questions, a collection whose sets
 * open with their questions and the comparison of two versions on them
 * (a saved one or a candidate, paid by its owner), and the comparisons so
 * far. */
export function AssistantEvaluations({
  assistant,
  models,
}: {
  assistant: Assistant;
  models: Model[];
}) {
  const { t } = useTranslation();
  const sets = useEvaluationSets(assistant.id);
  const creating = useCreating();
  const opened = useOpened<string>();
  const open = sets.data?.find((s) => s.id === opened.opened);
  return (
    <Stack gap={16}>
      <Collection
        error={<ErrorText error={sets.error} />}
        title={t('assistants.evaluations.sets')}
        note={t('assistants.evaluations.intro')}
        newLabel={t('assistants.evaluations.newSet')}
        onNew={creating.start}
        pending={sets.isPending}
        empty={
          sets.data?.length === 0 && {
            title: t('assistants.evaluations.noSets'),
            body: t('assistants.evaluations.noSetsBody'),
          }
        }
      >
        {sets.data?.map((set) => (
          <RecordRow
            key={set.id}
            title={set.name}
            onOpen={() => {
              opened.open(set.id);
            }}
          >
            <RecordDetail>
              {t('assistants.evaluations.count', { count: set.questions.length })}
            </RecordDetail>
          </RecordRow>
        ))}
      </Collection>
      {open && (
        <SetDialog assistant={assistant} models={models} set={open} onClose={opened.close} />
      )}
      {creating.opened && <NewSet assistantId={assistant.id} onClose={creating.close} />}
      <EvaluationList assistantId={assistant.id} name={assistant.displayName} />
    </Stack>
  );
}

/** The questions as the API takes them: one per line, blank ones left out. */
const linesOf = (text: string) =>
  text
    .split('\n')
    .map((q) => q.trim())
    .filter(Boolean);

/** A set's name and its questions, one per line. */
function SetFields({
  id,
  name,
  questions,
  onName,
  onQuestions,
}: {
  id: string;
  name: string;
  questions: string;
  onName: (name: string) => void;
  onQuestions: (questions: string) => void;
}) {
  const { t } = useTranslation();
  return (
    <>
      <TextField
        id={`${id}-name`}
        label={t('assistants.evaluations.name')}
        value={name}
        onChange={(e) => {
          onName(e.target.value);
        }}
        required
        maxLength={100}
      />
      <TextArea
        id={`${id}-questions`}
        label={t('assistants.evaluations.questions')}
        hint={t('assistants.evaluations.questionsHint')}
        value={questions}
        onChange={(e) => {
          onQuestions(e.target.value);
        }}
        rows={4}
        required
      />
    </>
  );
}

/** Saves a new set. */
function NewSet({ assistantId, onClose }: { assistantId: string; onClose: () => void }) {
  const { t } = useTranslation();
  const save = useSaveEvaluationSet(assistantId);
  const [name, setName] = useState('');
  const [questions, setQuestions] = useState('');
  return (
    <FormDialog
      title={t('assistants.evaluations.newSet')}
      submitLabel={t('assistants.evaluations.createSet')}
      pending={save.isPending}
      onClose={onClose}
      onSubmit={() => {
        save.mutate({ name, questions: linesOf(questions) }, { onSuccess: onClose });
      }}
    >
      <SetFields
        id={`evaluation-set-new-${assistantId}`}
        name={name}
        questions={questions}
        onName={setName}
        onQuestions={setQuestions}
      />
      <ErrorText error={save.error} invalid={t('assistants.evaluations.invalidSet')} />
    </FormDialog>
  );
}

/** One set: its questions, read first and changed with Edit; comparing
 * two versions on it; and its deletion. */
function SetDialog({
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
  const save = useSaveEvaluationSet(assistant.id, set.id);
  const [comparing, setComparing] = useState(false);
  const [deleting, setDeleting] = useState(false);
  return (
    <SideDialog title={set.name} eyebrow={t('assistants.evaluations.setEyebrow')} onClose={onClose}>
      <Stack gap={24}>
        <SetQuestions assistantId={assistant.id} set={set} />
        <div>
          <Button
            onClick={() => {
              setComparing(true);
            }}
          >
            {t('assistants.evaluations.compare')}
          </Button>
        </div>
        <DangerPanel
          actions={[
            {
              title: t('assistants.evaluations.deleteSet', { name: set.name }),
              body: t('assistants.evaluations.deleteBody'),
              onClick: () => {
                setDeleting(true);
              },
            },
          ]}
        />
      </Stack>
      {comparing && (
        <StartAgentEvaluation
          assistant={assistant}
          models={models}
          set={set}
          onClose={() => {
            setComparing(false);
          }}
        />
      )}
      <ConfirmDialog
        open={deleting}
        tone="danger"
        title={t('assistants.evaluations.deleteSet', { name: set.name })}
        body={t('assistants.evaluations.deleteBody')}
        confirmLabel={t('assistants.evaluations.deleteConfirm')}
        cancelLabel={t('ui.cancel')}
        busy={save.isPending}
        onConfirm={() => {
          save.mutate(null, {
            onSuccess: onClose,
            onSettled: () => {
              setDeleting(false);
            },
          });
        }}
        onClose={() => {
          setDeleting(false);
        }}
      />
    </SideDialog>
  );
}

/** A set's questions, read first and changed with its name by Edit. */
function SetQuestions({ assistantId, set }: { assistantId: string; set: EvaluationSet }) {
  const { t } = useTranslation();
  const save = useSaveEvaluationSet(assistantId, set.id);
  const [name, setName] = useState(set.name);
  const [questions, setQuestions] = useState('');
  return (
    <SettingsSection
      title={t('assistants.evaluations.questions')}
      facts={
        <ol>
          {set.questions.map((q, index) => (
            // The same question may stand twice.
            <li key={`${String(index)}-${q}`}>{q}</li>
          ))}
        </ol>
      }
      onEdit={() => {
        setName(set.name);
        setQuestions(set.questions.join('\n'));
        save.reset();
      }}
      onSave={(done) => {
        save.mutate({ name, questions: linesOf(questions) }, { onSuccess: done });
      }}
      saving={save.isPending}
    >
      <SetFields
        id={`evaluation-set-${set.id}`}
        name={name}
        questions={questions}
        onName={setName}
        onQuestions={setQuestions}
      />
      <ErrorText error={save.error} invalid={t('assistants.evaluations.invalidSet')} />
    </SettingsSection>
  );
}
