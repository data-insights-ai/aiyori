// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { ChoiceGroup, CreateFlow, DialogFooter, Stack, TextField } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { DoneButton, SideDialog } from '../../../ui/page/dialogs';
import { ErrorText } from '../../../ui/ErrorText';
import {
  BearerTokenField,
  bearerTokenOf,
  IssuedSecret,
  noBearerEdit,
  parseWords,
  useCreateWebhook,
  webhookSecrets,
  type BearerEdit,
  type Webhook,
} from '..';

/** Creates a webhook in a side dialog: its kind first, incoming or
 * outgoing, then its name (and an outgoing one's URL and trigger words);
 * its secret then shows once, until the dialog is closed. */
export function NewWebhookDialog({
  channelId,
  onClose,
}: {
  channelId: string;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const create = useCreateWebhook(channelId);
  const [step, setStep] = useState(0);
  const [kind, setKind] = useState<Webhook['kind']>('incoming');
  const [name, setName] = useState('');
  const [target, setTarget] = useState<Target>(emptyTarget);
  const title = t('integrations.webhook.new');
  return (
    <SideDialog title={create.data ? create.data.webhook.name : title} onClose={onClose}>
      {create.data && issued(create.data, onClose)}
      {!create.data && (
        <CreateFlow
          label={t('integrations.webhook.steps')}
          steps={[t('integrations.webhook.kind'), t('integrations.webhook.details')]}
          step={step}
          stateLabels={{
            done: t('integrations.webhook.stepDone'),
            current: t('integrations.webhook.stepCurrent'),
            upcoming: t('integrations.webhook.stepUpcoming'),
          }}
          backLabel={t('integrations.webhook.back')}
          nextLabel={t('integrations.webhook.next')}
          submitLabel={t('integrations.webhook.create')}
          cancelLabel={t('integrations.cancel')}
          busy={create.isPending}
          error=""
          onBack={() => {
            setStep(0);
          }}
          onNext={() => {
            setStep(1);
          }}
          onCancel={onClose}
          onSubmit={() => {
            create.mutate(newWebhookBody(kind, name, target));
          }}
        >
          {step === 0 ? (
            <KindChoice id={id} kind={kind} onChange={setKind} />
          ) : (
            <Stack variant="form">
              <TextField
                id={`${id}-name`}
                label={t('integrations.webhook.name')}
                hint={t('integrations.webhook.nameHint')}
                value={name}
                onChange={(event) => {
                  setName(event.target.value);
                }}
                required
                maxLength={80}
              />
              <TargetFields id={id} kind={kind} value={target} onChange={setTarget} />
              <ErrorText error={create.error} invalid={t('integrations.webhook.invalid')} />
            </Stack>
          )}
        </CreateFlow>
      )}
    </SideDialog>
  );
}

/** Whether the webhook brings messages in or sends them out. */
function KindChoice({
  id,
  kind,
  onChange,
}: {
  id: string;
  kind: Webhook['kind'];
  onChange: (kind: Webhook['kind']) => void;
}) {
  const { t } = useTranslation();
  return (
    <ChoiceGroup
      legend={t('integrations.webhook.kind')}
      name={`${id}-kind`}
      appearance="cards"
      value={kind}
      onChange={(value) => {
        onChange(value === 'outgoing' ? 'outgoing' : 'incoming');
      }}
      options={[
        {
          value: 'incoming',
          label: t('integrations.webhook.incoming'),
          description: t('integrations.webhook.incomingHint'),
        },
        {
          value: 'outgoing',
          label: t('integrations.webhook.outgoing'),
          description: t('integrations.webhook.outgoingHint'),
        },
      ]}
    />
  );
}

/** What TargetFields edit. */
export interface Target {
  url: string;
  words: string;
  bearer: BearerEdit;
}

export const emptyTarget: Target = { url: '', words: '', bearer: noBearerEdit };

/** A webhook as stored, when it is changed rather than created. */
export interface SavedTarget {
  url: string;
  bearerTokenSet: boolean;
  /** Only an admin changes its token. */
  locked?: boolean;
}

/** Whether the bearer token field shows: for a URL the webhook has or
 * gets, and for a webhook an admin set up only to an admin, unless the
 * owner's new URL makes it theirs. */
export function bearerShown(kind: Webhook['kind'], value: Target, saved?: SavedTarget): boolean {
  const url = value.url.trim();
  const editable = !saved?.locked || url !== saved.url;
  return (kind === 'outgoing' || url !== '') && editable;
}

/** The request's bearerToken of a target, only when it changes and its
 * field shows: an edit typed before the field went away is not sent. */
export function bearerOfTarget(
  kind: Webhook['kind'],
  target: Target,
  saved?: SavedTarget,
): { bearerToken?: string } {
  const bearerToken = bearerShown(kind, target, saved) ? bearerTokenOf(target.bearer) : undefined;
  return bearerToken === undefined ? {} : { bearerToken };
}

/** An outgoing webhook's URL and trigger words, comma separated; an
 * incoming one's optional action URL, where the answers to its buttons
 * and forms go; and the bearer token of whichever URL it has. */
export function TargetFields({
  id,
  kind,
  value,
  onChange,
  saved,
}: {
  id: string;
  kind: Webhook['kind'];
  value: Target;
  onChange: (value: Target) => void;
  saved?: SavedTarget;
}) {
  const { t } = useTranslation();
  const outgoing = kind === 'outgoing';
  const bearer = bearerShown(kind, value, saved) && (
    <BearerTokenField
      id={id}
      set={saved?.bearerTokenSet ?? false}
      urlChanged={value.url.trim() !== (saved?.url ?? '')}
      value={value.bearer}
      onChange={(edit) => {
        onChange({ ...value, bearer: edit });
      }}
    />
  );
  return (
    <>
      <TextField
        id={`${id}-url`}
        type="url"
        label={t(outgoing ? 'integrations.webhook.url' : 'integrations.webhook.actionUrl')}
        hint={t(outgoing ? 'integrations.webhook.urlHint' : 'integrations.webhook.actionUrlHint')}
        value={value.url}
        onChange={(event) => {
          onChange({ ...value, url: event.target.value });
        }}
        required={outgoing}
        maxLength={2048}
      />
      {outgoing && (
        <TextField
          id={`${id}-words`}
          label={t('integrations.webhook.words')}
          hint={t('integrations.webhook.wordsHint')}
          value={value.words}
          onChange={(event) => {
            onChange({ ...value, words: event.target.value });
          }}
        />
      )}
      {bearer}
    </>
  );
}

/** The new webhook's URL with its token and its signing secret, shown
 * once, and Done: elements, not a component, so the footer stays the
 * dialog's own and is pinned. */
function issued(
  webhook: NonNullable<ReturnType<typeof useCreateWebhook>['data']>,
  onClose: () => void,
) {
  return [
    <IssuedSecret key="secret" name={webhook.webhook.name} {...webhookSecrets(webhook)} />,
    <DialogFooter key="footer">
      <DoneButton onClose={onClose} />
    </DialogFooter>,
  ];
}

/** The request that creates the webhook: an outgoing one's URL and
 * trigger words, an incoming one's action URL if it has one, and the
 * bearer token of that URL. */
function newWebhookBody(kind: Webhook['kind'], name: string, target: Target) {
  if (kind === 'outgoing')
    return {
      kind,
      name,
      url: target.url,
      triggerWords: parseWords(target.words),
      ...bearerOfTarget(kind, target),
    };
  return {
    kind,
    name,
    ...(target.url === '' ? {} : { url: target.url, ...bearerOfTarget(kind, target) }),
  };
}
