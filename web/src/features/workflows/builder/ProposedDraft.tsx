// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Panel, Stack, Toolbar } from '@data-insights-ai/ui';
import { useNavigate } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { ConfirmedRemoval } from '../../../ui/page/dialogs';
import { SaveProblem } from '../../../ui/page/conflict';
import { useMe } from '../../identity';
import { ForeignInput } from '../../notify';
import { usePersonLookup } from '../../people/directory';
import { useListTime } from '../../people/preferences';
import { recordLink } from '../builderLink';
import { StepFacts, useStoredWorkflow } from '../editor';
import type { Workflow } from '../queries';
import { useDeleteWorkflow, useSetEnabled } from '../record';
import type { Draft } from './draftState';

/**
 * What an assistant proposed, above its builder (docs/explanation/workflows.md,
 * "Proposed by an assistant"): who proposed it and until when it waits,
 * what its person did not write, and every step with what it does and
 * reaches. "Enable" is the person's own act and makes it their workflow.
 * It enables the version the page shows and nothing newer: changes are
 * saved first, and one written meanwhile is a conflict to reload.
 */
export function ProposedDraft({ draft }: { draft: Draft }) {
  const { t } = useTranslation();
  const { base, changed } = draft;
  if (!base?.proposal) return null;
  const foreign = base.proposal.foreignInput;
  return (
    <Panel title={t('workflows.draft.title')} heading={2}>
      <Stack gap={16}>
        <Provenance proposal={base.proposal} />
        <ForeignInput
          values={foreign}
          title={t('workflows.draft.foreignTitle')}
          intro={t('workflows.draft.foreign')}
        />
        <p>{t('workflows.draft.reach')}</p>
        <StepFacts foreign={foreign.flatMap((f) => f.paths)} />
        {changed && <p>{t('workflows.draft.saveFirst')}</p>}
        <Enable workflow={base} changed={changed} restart={draft.restart} />
      </Stack>
    </Panel>
  );
}

/** Who proposed it, when, and that it runs nothing yet. */
function Provenance({ proposal }: { proposal: NonNullable<Workflow['proposal']> }) {
  const { t } = useTranslation();
  const lookup = usePersonLookup();
  const when = useListTime();
  const me = useMe().data?.id;
  const by = proposal.proposedBy;
  const at = when(proposal.proposedAt);
  const name = (by && lookup(by)?.displayName) ?? t('workflows.draft.someAgent');
  return (
    <p>
      {by !== undefined && by === me
        ? t('workflows.draft.byKey', { at })
        : t('workflows.draft.by', { name, at })}{' '}
      {t('workflows.draft.waits', { until: when(proposal.expiresAt) })}
    </p>
  );
}

function Enable({
  workflow,
  changed,
  restart,
}: {
  workflow: Workflow;
  changed: boolean;
  restart: (w: Workflow) => void;
}) {
  const { t } = useTranslation();
  const enable = useSetEnabled(workflow);
  const stored = useStoredWorkflow(workflow.id);
  const navigate = useNavigate();
  return (
    <>
      <Toolbar>
        <Button
          loading={enable.isPending}
          disabled={changed}
          onClick={() => {
            enable.mutate(true, {
              onSuccess: (enabled) => {
                restart(enabled);
                void navigate(recordLink(enabled));
              },
            });
          }}
        >
          {t('workflows.draft.enable')}
        </Button>
      </Toolbar>
      <SaveProblem
        error={enable.error}
        conflict={t('workflows.draft.conflict')}
        invalid={t('workflows.editor.invalid')}
        reload={stored.refetch}
        restart={(w: Workflow) => {
          restart(w);
          enable.reset();
        }}
      />
    </>
  );
}

/** Deletes the proposed workflow and leads back to its list. */
export function DiscardDraft({ workflow }: { workflow: Workflow }) {
  const { t } = useTranslation();
  const remove = useDeleteWorkflow(workflow);
  const navigate = useNavigate();
  return (
    <ConfirmedRemoval
      title={t('workflows.draft.deleteTitle', { name: workflow.name })}
      body={t('workflows.draft.deleteBody')}
      label={t('workflows.draft.delete')}
      confirmLabel={t('workflows.draft.delete')}
      pending={remove.isPending}
      error={<ErrorText error={remove.error} />}
      remove={(close) => {
        remove.mutate(undefined, {
          onSuccess: () => {
            void navigate(recordLink(workflow, false));
          },
          onSettled: close,
        });
      }}
    />
  );
}
