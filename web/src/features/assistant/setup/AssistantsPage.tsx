// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Loading,
  Notice,
  NoticeBody,
  NoticeText,
  NoticeTitle,
  RecordDetail,
  RecordMark,
  RecordStatus,
  Stack,
  StatusPill,
} from '@data-insights-ai/ui';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { FormDialog } from '../../../ui/page/dialogs';
import { Collection, RecordRow, useCreating, useOpened } from '../../../ui/lists/collection';
import { ScopeTabs } from '../../../ui/lists/ScopeTabs';
import { useMe } from '../../identity';
import { ErrorText } from '../../../ui/ErrorText';
import { MorningSummary } from './MorningSummary';
import { AssistantDialog, modelLabel } from './AssistantDialog';
import { AssistantFieldset, firstModel, useAssistantFields } from './AssistantForm';
import { noLimit } from './ConnectorLimit';
import {
  type Assistant,
  type AssistantRequest,
  useAssistantModels,
  useAssistants,
  useCreateAssistant,
} from '..';
import { useNames } from '../../people/directory';
import { OrganizationInstructions } from '../instructions';

type Model = components['schemas']['AssistantModel'];
type List = 'mine' | 'organization' | 'others';

/** The model catalog and the assistants, for both sections. */
function useAssistantsView() {
  const assistants = useAssistants();
  const catalog = useAssistantModels();
  return {
    all: assistants.data ?? [],
    models: catalog.data?.items ?? [],
    catalog,
    pending: assistants.isPending || catalog.isPending,
    error: assistants.error ?? catalog.error,
  };
}

/** The assistants on Settings → Agents: the caller's own, created, changed
 * and disabled here, and the organization's, read-only, so a member sees
 * their model and instructions before mentioning one. Above them the
 * organization's instructions, read-only. */
export function MyAssistantsPage() {
  const me = useMe().data;
  const view = useAssistantsView();
  return (
    <Frame view={view}>
      <OrganizationInstructions manage={false} />
      <ScopeTabs scopes={['mine', 'organization']}>
        {(scope) =>
          scope === 'mine' ? (
            <AssistantList
              list="mine"
              owner="me"
              items={view.all.filter((a) => a.ownerId !== undefined && a.ownerId === me?.id)}
              models={view.models}
              manage
              admin={false}
            />
          ) : (
            <AssistantList
              list="organization"
              items={view.all.filter((a) => a.ownerId === undefined)}
              models={view.models}
              manage={false}
              admin={false}
            />
          )
        }
      </ScopeTabs>
    </Frame>
  );
}

/** The assistants on Administration → Agents: the organization's and every
 * person's, for admins, who manage them all; the organization's
 * instructions have their own page (/admin/ai/instructions). */
export function OrganizationAssistantsPage() {
  const me = useMe().data;
  const name = useNames();
  const view = useAssistantsView();
  return (
    <Frame view={view}>
      <ScopeTabs scopes={['organization', 'people']}>
        {(scope) =>
          scope === 'organization' ? (
            <AssistantList
              list="organization"
              owner="organization"
              items={view.all.filter((a) => a.ownerId === undefined)}
              models={view.models}
              manage
              admin
            />
          ) : (
            <AssistantList
              list="others"
              items={view.all.filter((a) => a.ownerId !== undefined && a.ownerId !== me?.id)}
              models={view.models}
              manage
              admin
              ownerName={(a) => name(a.ownerId ?? '')}
            />
          )
        }
      </ScopeTabs>
    </Frame>
  );
}

/** The warning when no key of any provider is in place, above the lists. */
function Frame({
  view,
  children,
}: {
  view: ReturnType<typeof useAssistantsView>;
  children: React.ReactNode;
}) {
  const { t } = useTranslation();
  const { catalog } = view;
  return (
    <Stack>
      {catalog.data && !catalog.data.items.some((m) => m.keyed) && (
        <Notice tone="warn">
          <NoticeText>
            <NoticeTitle>{t('assistants.noKey')}</NoticeTitle>
            <NoticeBody>{t('assistants.noKeyBody')}</NoticeBody>
          </NoticeText>
        </Notice>
      )}
      <ErrorText error={view.error} />
      {/* A list that did not load is not an empty one. */}
      {view.pending ? <Loading label={t('ui.loading')} /> : !view.error && children}
    </Stack>
  );
}

/** One scope's assistants: its toolbar, with "New assistant" where the
 * caller creates them (`owner`), and the rows, each opening its record. */
function AssistantList({
  list,
  owner,
  items,
  models,
  manage,
  admin,
  ownerName,
}: {
  list: List;
  owner?: AssistantRequest['owner'];
  items: Assistant[];
  models: Model[];
  manage: boolean;
  /** On Administration → Agents. */
  admin: boolean;
  ownerName?: (a: Assistant) => string;
}) {
  const { t } = useTranslation();
  const creating = useCreating();
  const opened = useOpened<string>();
  const open = items.find((a) => a.id === opened.opened);
  return (
    <Stack gap={16}>
      <Collection
        title={t(`assistants.${list}`)}
        note={t(`assistants.note.${list}`)}
        newLabel={t('assistants.create')}
        onNew={owner ? creating.start : undefined}
        pending={false}
        empty={
          items.length === 0 && {
            title: t(`assistants.${list}Empty`),
            body: t(`assistants.${list}EmptyBody`),
          }
        }
      >
        {items.map((a) => (
          <AssistantRow
            key={a.id}
            assistant={a}
            models={models}
            owner={ownerName?.(a)}
            onOpen={() => {
              opened.open(a.id);
            }}
          />
        ))}
      </Collection>
      {open && (
        <AssistantDialog
          assistant={open}
          models={models}
          manage={manage}
          admin={admin}
          onClose={opened.close}
          {...(ownerName ? { owner: ownerName(open) } : {})}
        />
      )}
      {owner && creating.opened && (
        <NewAssistant owner={owner} models={models} onClose={creating.close} />
      )}
    </Stack>
  );
}

/** One assistant's row: its initials, name, model and owner, and its state. */
function AssistantRow({
  assistant: a,
  models,
  owner,
  onOpen,
}: {
  assistant: Assistant;
  models: Model[];
  owner: string | undefined;
  onOpen: () => void;
}) {
  const { t } = useTranslation();
  return (
    <RecordRow title={a.displayName} onOpen={onOpen}>
      <RecordMark>
        {/* Its own initials; decoration, the name stands beside it. */}
        <span className="avatar" aria-hidden="true">
          {a.initials}
        </span>
      </RecordMark>
      <RecordDetail>{[modelLabel(a, models), owner].filter(Boolean).join(' · ')}</RecordDetail>
      {(a.disabled || a.default) && (
        <RecordStatus>
          {a.default && <StatusPill tone="ok">{t('assistants.default')}</StatusPill>}
          {a.disabled && <StatusPill tone="warn">{t('assistants.disabled')}</StatusPill>}
        </RecordStatus>
      )}
    </RecordRow>
  );
}

/** Creates an assistant for owner; the new assistant's row is in the
 * list. One's own assistant then offers a morning summary in the same
 * dialog; any other closes it. */
function NewAssistant({
  owner,
  models,
  onClose,
}: {
  owner: AssistantRequest['owner'];
  models: Model[];
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const create = useCreateAssistant();
  const { fields, set } = useAssistantFields({
    displayName: '',
    initials: '',
    ...firstModel(models),
    instructions: '',
    browser: false,
    workspace: false,
    web: false,
    connectorLimit: noLimit,
  });
  return (
    <FormDialog
      eyebrow={t('assistants.eyebrow')}
      title={t('assistants.create')}
      lede={t('assistants.intro')}
      submitLabel={t('assistants.createAction')}
      pending={create.isPending}
      onClose={onClose}
      onSubmit={() => {
        const initials = fields.initials.trim();
        create.mutate(
          {
            displayName: fields.displayName,
            owner,
            provider: fields.provider,
            model: fields.model,
            instructions: fields.instructions,
            browser: fields.browser,
            workspace: fields.workspace,
            web: fields.web,
            ...(fields.connectorLimit.limited ? { connectorLimit: fields.connectorLimit } : {}),
            ...(initials === '' ? {} : { initials }),
          },
          owner === 'me' ? {} : { onSuccess: onClose },
        );
      }}
      done={
        create.data && owner === 'me' ? (
          <Stack gap={16}>
            <Notice tone="ok" variant="line">
              <NoticeTitle>
                {t('assistants.created', { name: create.data.displayName })}
              </NoticeTitle>
            </Notice>
            <MorningSummary assistantId={create.data.id} name={create.data.displayName} />
          </Stack>
        ) : undefined
      }
    >
      <AssistantFieldset id={id} fields={fields} set={set} models={models} />
      <ErrorText error={create.error} invalid={t('assistants.invalid')} />
    </FormDialog>
  );
}
