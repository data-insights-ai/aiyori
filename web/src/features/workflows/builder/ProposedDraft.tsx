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
import {
  MarkedValue,
  StepFacts,
  type WorkflowNode,
  at,
  stepsOf,
  useEditing,
  useStoredWorkflow,
} from '../editor';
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
          show={(value) => <MarkedValue value={value} />}
        />
        <p>{t('workflows.draft.reach')}</p>
        {/* The marks are the saved version's; a step moved since would carry another's. */}
        <StepFacts foreign={changed ? [] : foreign.flatMap((f) => f.paths)} />
        {changed && <p>{t('workflows.draft.saveFirst')}</p>}
        <Confirming />
        <Enable workflow={base} changed={changed} restart={draft.restart} />
      </Stack>
    </Panel>
  );
}

/** Says that "Enable" is also the yes to the calls the steps make. */
function Confirming() {
  const { t } = useTranslation();
  const { definition, kinds } = useEditing();
  const calls = stepsOf(definition, kinds).some((path) => {
    const { kind } = at(definition, path) as WorkflowNode;
    return kind === 'call' || kind === 'connector';
  });
  return calls && <p>{t('workflows.draft.confirmsCalls')}</p>;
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
  restart: () => void;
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
            // Its refetch takes this panel away, and with it what mutate would call.
            enable.mutateAsync(true).then(
              (enabled) => {
                restart();
                void navigate(recordLink(enabled));
              },
              () => undefined,
            );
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
        restart={() => {
          restart();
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
