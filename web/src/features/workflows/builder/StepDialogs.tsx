// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Select } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { FormDialog } from '../../../ui/page/dialogs';
import {
  type Path,
  type StepList,
  type WorkflowNode,
  at,
  insertStep,
  moveStepTo,
  targetsOf,
  useEditing,
  useKindLabel,
} from '../editor';

// The ways without dragging (WCAG 2.2, 2.5.7): "Add step" at a drop
// point picks the new step's kind from the catalog the policy allows;
// "Move to branch" picks the list a step goes to the end of.

/** A new step of a kind the policy allows at `index` of `list`, which
 * `onAdded` then selects. */
export function AddStepDialog({
  list,
  index,
  onAdded,
  onClose,
}: {
  list: Path;
  index: number;
  onAdded: (path: Path) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const label = useKindLabel();
  const { kinds, stepKinds, change, announce } = useEditing();
  const id = useId();
  const offered = kinds.filter(
    (k) => k.role === 'step' && (stepKinds === undefined || stepKinds.includes(k.kind)),
  );
  const [kind, setKind] = useState('');
  const chosen = offered.some((k) => k.kind === kind) ? kind : (offered[0]?.kind ?? '');
  return (
    <FormDialog
      title={t('workflows.builder.addTitle')}
      submitLabel={t('workflows.editor.addStep')}
      pending={false}
      canSubmit={chosen !== ''}
      onSubmit={() => {
        change((d) => insertStep(d, list, index, chosen));
        announce(t('workflows.editor.added', { n: index + 1, kind: label('step', chosen) }));
        onAdded([...list, index]);
      }}
      onClose={onClose}
    >
      <Select
        id={id}
        label={t('workflows.editor.newStepKind')}
        value={chosen}
        hint={t(`workflows.kindLine.${chosen}`, { defaultValue: '' })}
        onChange={(e) => {
          setKind(e.target.value);
        }}
      >
        {offered.map((k) => (
          <option key={k.kind} value={k.kind}>
            {label('step', k.kind)}
          </option>
        ))}
      </Select>
    </FormDialog>
  );
}

/** What a list is called: the workflow's own, or the step that holds it
 * and its branch ("Condition check › Branch 1 of 2: If it holds"). */
function useListName() {
  const { t } = useTranslation();
  const label = useKindLabel();
  const { definition } = useEditing();
  return (l: StepList) => {
    if (!l.owner) return t('workflows.editor.then');
    const owner = at(definition, l.owner) as WorkflowNode;
    const step = t('workflows.builder.stepNamed', {
      kind: label('step', owner.kind),
      id: typeof owner.id === 'string' ? owner.id : '',
    });
    const branch =
      l.branch === undefined
        ? t(`workflows.field.${l.field ?? ''}`)
        : t('workflows.builder.branchOf', {
            n: l.branch + 1,
            count: (owner.branches as unknown[] | undefined)?.length ?? 0,
          });
    return `${step} › ${branch}`;
  };
}

/** Moves the step at `path` to the end of another list, which `onMoved`
 * then selects it in. */
export function MoveToBranchDialog({
  path,
  onMoved,
  onClose,
}: {
  path: Path;
  onMoved: (path: Path) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const label = useKindLabel();
  const name = useListName();
  const { definition, kinds, change, announce } = useEditing();
  const id = useId();
  const targets = targetsOf(definition, kinds, path);
  const [chosen, setChosen] = useState(0);
  const node = at(definition, path) as WorkflowNode | undefined;
  const target = targets[chosen];
  return (
    <FormDialog
      title={t('workflows.builder.moveTitle', { kind: label('step', node?.kind ?? '') })}
      submitLabel={t('workflows.builder.move')}
      pending={false}
      canSubmit={target !== undefined}
      onSubmit={() => {
        if (!target) return;
        const [next, moved] = moveStepTo(definition, path, target.list);
        change(() => next);
        announce(t('workflows.builder.movedTo', { list: name(target) }));
        onMoved(moved);
      }}
      onClose={onClose}
    >
      <Select
        id={id}
        label={t('workflows.builder.branch')}
        value={String(chosen)}
        onChange={(e) => {
          setChosen(Number(e.target.value));
        }}
      >
        {targets.map((l, i) => (
          <option key={l.list.join('/')} value={i}>
            {name(l)}
          </option>
        ))}
      </Select>
    </FormDialog>
  );
}
