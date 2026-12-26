// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { ChoiceGroup } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { FormDialog } from '../../../ui/page/dialogs';
import { ChannelField } from '../../assistant';
import { DefinitionError } from './DefinitionError';
import { DefinitionFields } from './DefinitionFields';
import {
  type Choice,
  type Definition,
  type DraftRequest,
  type TemplateScope,
  useAgentSkills,
  useAgentWorkflows,
  useChannelDocuments,
  useCreateTemplate,
  useDraftTemplate,
} from './queries';
import { ScopeChoice } from './ScopeChoice';

/**
 * Makes a template from an agent, in two steps: what goes along (its
 * workflows, skills and a channel's documents), then the draft's texts,
 * which the person reads and edits before it is stored.
 */
export function SaveAsTemplate({
  agentId,
  scopes,
  onClose,
}: {
  agentId: string;
  scopes: readonly TemplateScope[];
  onClose: () => void;
}) {
  const [draft, setDraft] = useState<Definition | undefined>();
  return draft ? (
    <DraftTexts draft={draft} scopes={scopes} onClose={onClose} />
  ) : (
    <SetupChoice agentId={agentId} onDraft={setDraft} onClose={onClose} />
  );
}

function SetupChoice({
  agentId,
  onDraft,
  onClose,
}: {
  agentId: string;
  onDraft: (definition: Definition) => void;
  onClose: () => void;
}) {
  const { t, i18n } = useTranslation();
  const id = useId();
  const draft = useDraftTemplate();
  const [channel, setChannel] = useState('');
  const own = useAgentWorkflows(agentId);
  const inChannel = useAgentWorkflows(agentId, channel);
  const skills = useAgentSkills(agentId);
  const documents = useChannelDocuments(channel);
  const [chosen, setChosen] = useState({ workflows: [], skills: [], documents: [] } as Chosen);
  const workflows = [...(own.data ?? []), ...(channel ? (inChannel.data ?? []) : [])];
  const groups = [
    { key: 'workflows' as const, choices: workflows },
    { key: 'skills' as const, choices: skills.data ?? [] },
    { key: 'documents' as const, choices: channel ? (documents.data ?? []) : [] },
  ];
  // What another channel had is not asked for once it is left.
  const offered = (key: keyof Chosen) => {
    const ids = groups.find((g) => g.key === key)?.choices.map((c) => c.id) ?? [];
    return chosen[key].filter((x) => ids.includes(x));
  };
  return (
    <FormDialog
      eyebrow={t('templates.eyebrow')}
      title={t('templates.written.save')}
      lede={t('templates.written.saveLede')}
      submitLabel={t('templates.written.next')}
      pending={draft.isPending}
      onSubmit={() => {
        const request: DraftRequest = {
          agentId,
          language: languageOf(i18n.language),
          workflowIds: offered('workflows'),
          skillIds: offered('skills'),
          documentIds: offered('documents'),
        };
        draft.mutate(request, { onSuccess: onDraft });
      }}
      onClose={onClose}
    >
      <ChannelField
        id={`${id}-channel`}
        label={t('templates.written.channel')}
        hint={t('templates.written.channelHint')}
        value={channel}
        onChange={setChannel}
      />
      {groups.map(({ key, choices }) => (
        <Choices
          key={key}
          name={`${id}-${key}`}
          legend={t(`templates.written.takes.${key}`)}
          choices={choices}
          value={offered(key)}
          onChange={(ids) => {
            setChosen((c) => ({ ...c, [key]: ids }));
          }}
        />
      ))}
      <ErrorText error={own.error ?? inChannel.error ?? skills.error ?? documents.error} />
      <ErrorText error={draft.error} invalid={t('templates.written.notDrafted')} />
    </FormDialog>
  );
}

type Chosen = Record<'workflows' | 'skills' | 'documents', string[]>;

const languageOf = (language: string): DraftRequest['language'] => {
  const short = language.slice(0, 2);
  return short === 'de' || short === 'es' ? short : 'en';
};

function Choices({
  name,
  legend,
  choices,
  value,
  onChange,
}: {
  name: string;
  legend: string;
  choices: Choice[];
  value: string[];
  onChange: (ids: string[]) => void;
}) {
  if (choices.length === 0) return null;
  return (
    <ChoiceGroup
      name={name}
      legend={legend}
      appearance="list"
      multiple
      value={value}
      options={choices.map((c) => ({ value: c.id, label: c.name }))}
      onChange={onChange}
    />
  );
}

function DraftTexts({
  draft,
  scopes,
  onClose,
}: {
  draft: Definition;
  scopes: readonly TemplateScope[];
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const create = useCreateTemplate();
  const [definition, setDefinition] = useState(draft);
  const [scope, setScope] = useState<TemplateScope>(scopes[0] ?? 'person');
  return (
    <FormDialog
      size="lg"
      eyebrow={t('templates.eyebrow')}
      title={t('templates.written.check')}
      lede={t('templates.written.checkLede')}
      submitLabel={t('templates.written.saveSubmit')}
      pending={create.isPending}
      onSubmit={() => {
        create.mutate({ scope, definition }, { onSuccess: onClose });
      }}
      onClose={onClose}
    >
      <ScopeChoice scopes={scopes} value={scope} onChange={setScope} />
      <DefinitionFields definition={definition} onChange={setDefinition} />
      <DefinitionError error={create.error} />
    </FormDialog>
  );
}
