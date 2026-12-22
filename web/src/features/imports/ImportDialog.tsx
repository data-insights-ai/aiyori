// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Checkbox,
  Dialog,
  DialogFooter,
  Fact,
  FactList,
  Notice,
  Select,
  Stack,
} from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { regional } from '../../i18n/regional';
import { ErrorText } from '../../ui/ErrorText';
import { type PeopleChoices, ImportPeople } from './ImportPeople';
import { type Import, startable, useDeleteImport, useStartImport } from './importQueries';

const countNames = [
  'people',
  'matched',
  'removed',
  'bots',
  'channels',
  'conversations',
  'messages',
  'reactions',
  'pins',
  'saved',
  'files',
  'emoji',
  'skipped',
  'unresolvedMentions',
] as const;

/** What the dialog asks before an import runs: the team and bots, then,
 * as the next step, where the people go; submit moves on or runs it. */
function useImportSteps(run: Import, onClose: () => void) {
  const [team, setTeam] = useState(run.team ?? run.teams[0]?.name ?? '');
  const [bots, setBots] = useState<string[]>(run.confirmedBots ?? []);
  const [step, setStep] = useState<'choices' | 'people'>('choices');
  const [choices, setChoices] = useState<PeopleChoices>({});
  const start = useStartImport();
  // A ready run with a team stopped for its people: it shows only them.
  const paused = run.state === 'ready' && run.team !== undefined;
  const fresh = run.state === 'ready' && !paused;
  const atPeople = paused || (fresh && step === 'people');
  const submit = () => {
    if (!startable(run)) return;
    if (fresh && !atPeople) {
      setStep('people');
      return;
    }
    start.mutate(
      { id: run.id, team, bots, people: Object.values(choices) },
      { onSuccess: onClose },
    );
  };
  return {
    team,
    setTeam,
    bots,
    setBots,
    choices,
    setChoices,
    fresh,
    atPeople,
    submit,
    back: () => {
      setStep('choices');
    },
    pending: start.isPending,
    error: start.error,
  };
}

/** One import in a side dialog: what it made and skipped, and, while it
 * can start or go on, the team to import, the bots to bring in and, as
 * the next step, where its people go. */
export function ImportDialog({ run, onClose }: { run: Import; onClose: () => void }) {
  const { t } = useTranslation();
  const id = useId();
  const steps = useImportSteps(run, onClose);
  const remove = useDeleteImport();
  return (
    <Dialog
      open
      onClose={onClose}
      title={t('imports.dialogTitle')}
      closeLabel={t('imports.close')}
      placement="side"
      size="md"
      onSubmit={(event) => {
        event.preventDefault();
        steps.submit();
      }}
    >
      <Stack variant="form">
        {run.failure && <Notice tone="danger">{t(`imports.failures.${run.failure}`)}</Notice>}
        {steps.fresh && !steps.atPeople && (
          <Choices
            run={run}
            id={id}
            team={steps.team}
            bots={steps.bots}
            onTeam={steps.setTeam}
            onBots={steps.setBots}
          />
        )}
        {steps.atPeople && (
          <ImportPeople
            id={id}
            runId={run.id}
            team={steps.team}
            choices={steps.choices}
            onChoose={steps.setChoices}
          />
        )}
        <ImportFacts run={run} />
        <ErrorText error={steps.error ?? remove.error} />
      </Stack>
      <DialogFooter note={startable(run) ? t('imports.noMail') : undefined}>
        <ImportActions
          run={run}
          atPeople={steps.atPeople}
          pending={steps.pending}
          onBack={steps.back}
          removing={remove.isPending}
          onDelete={() => {
            remove.mutate(run.id, { onSuccess: onClose });
          }}
        />
      </DialogFooter>
    </Dialog>
  );
}

interface FooterProps {
  run: Import;
  atPeople: boolean;
  pending: boolean;
  onBack: () => void;
  removing: boolean;
  onDelete: () => void;
}

/** Back from the people, delete, and the button that moves on or runs,
 * in the dialog's DialogFooter, which pins them. */
function ImportActions({ run, atPeople, pending, onBack, removing, onDelete }: FooterProps) {
  const { t } = useTranslation();
  const canStart = startable(run);
  // A run with a team was started before: it goes on.
  const started = run.team !== undefined;
  const submit = started ? 'resume' : atPeople ? 'run' : 'next';
  return (
    <>
      {atPeople && !started && (
        <Button variant="secondary" type="button" onClick={onBack}>
          {t('imports.back')}
        </Button>
      )}
      {!atPeople && !['uploading', 'analyzing', 'importing'].includes(run.state) && (
        <Button variant="secondary" type="button" loading={removing} onClick={onDelete}>
          {t('imports.delete')}
        </Button>
      )}
      {canStart && (
        <Button type="submit" loading={pending}>
          {t(`imports.${submit}`)}
        </Button>
      )}
    </>
  );
}

/** The counts and the first lines skipped, with why. */
function ImportFacts({ run }: { run: Import }) {
  const { t, i18n } = useTranslation();
  const count = new Intl.NumberFormat(regional(i18n.language));
  if (run.state === 'uploading' || run.state === 'analyzing' || run.state === 'ready') return null;
  return (
    <>
      <FactList>
        {countNames.map((name) => (
          <Fact key={name} label={t(`imports.counts.${name}`)}>
            {count.format(run.counts[name])}
          </Fact>
        ))}
      </FactList>
      {run.problems.length > 0 && (
        <ul aria-label={t('imports.problems')}>
          {run.problems.map((p) => (
            <li key={`${String(p.line)}-${p.reason}-${p.name ?? ''}`}>
              {t('imports.problem', {
                line: count.format(p.line),
                reason: t(`imports.skips.${p.reason}`, { name: p.name ?? '' }),
              })}
            </li>
          ))}
        </ul>
      )}
    </>
  );
}

interface ChoicesProps {
  run: Import;
  id: string;
  team: string;
  bots: string[];
  onTeam: (team: string) => void;
  onBots: (bots: string[]) => void;
}

/** The team to import and the bots to bring in, of a read export. */
function Choices({ run, id, team, bots, onTeam, onBots }: ChoicesProps) {
  const { t } = useTranslation();
  return (
    <>
      <Select
        id={`${id}-team`}
        label={t('imports.team')}
        hint={t('imports.teamHint')}
        value={team}
        onChange={(event) => {
          onTeam(event.target.value);
        }}
      >
        {run.teams.map((choice) => (
          <option key={choice.name} value={choice.name}>
            {choice.displayName || choice.name}
          </option>
        ))}
      </Select>
      {run.bots.map((b) => (
        <Checkbox
          key={b.username}
          id={`${id}-bot-${b.username}`}
          label={t('imports.bot', { name: b.displayName || b.username })}
          description={t('imports.botHint')}
          checked={bots.includes(b.username)}
          onChange={(event) => {
            onBots(
              event.target.checked ? [...bots, b.username] : bots.filter((x) => x !== b.username),
            );
          }}
        />
      ))}
    </>
  );
}
