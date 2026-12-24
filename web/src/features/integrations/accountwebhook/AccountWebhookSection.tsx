// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  ConfirmDialog,
  Disclosure,
  Fact,
  FactList,
  Stack,
  TextField,
  Toolbar,
} from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { SettingsSection } from '../../../ui/page/settings';
import {
  BearerTokenFact,
  BearerTokenField,
  bearerTokenOf,
  DeliveryLog,
  IssuedSecret,
  noBearerEdit,
  RotateSecretDialog,
  useAccountWebhook,
  useAccountWebhookDeliveries,
  useDeleteAccountWebhook,
  useRotateAccountWebhook,
  useSetAccountWebhook,
  type AccountWebhook,
  type BearerEdit,
} from '..';
import type { ExternalAgentRef } from '../../slots';

/**
 * An outside agent's webhook, in its dialog: the URL its tool hears at
 * of each direct message, mention and reply in a thread it follows, set
 * and changed in place where the caller may (`set`), its secret shown once
 * when it is made or replaced, its delivery log, and deleting it, which
 * whoever sees it may.
 */
export function AccountWebhookSection({
  account,
  set,
}: {
  account: ExternalAgentRef;
  set: boolean;
}) {
  const { t } = useTranslation();
  const hook = useAccountWebhook(account.id);
  const save = useSetAccountWebhook(account.id);
  const rotate = useRotateAccountWebhook(account.id);
  const issued = rotate.data ?? (save.data && 'secret' in save.data ? save.data : undefined);
  const current = hook.data;
  if (hook.isPending) return null;
  return (
    <Stack gap={16}>
      <ErrorText error={hook.error} />
      {set ? (
        <Target account={account} current={current ?? null} save={save} />
      ) : (
        <>
          <h3>{t('integrations.account.title')}</h3>
          <FactList layout="stacked">
            <Fact label={t('integrations.account.url')} mono>
              {current?.url ?? t('integrations.account.none')}
            </Fact>
            {current && <BearerTokenFact set={current.bearerTokenSet} />}
          </FactList>
        </>
      )}
      <p className="hint">{t('integrations.account.hint')}</p>
      {issued && <IssuedSecret name={account.displayName} signing={issued.secret} />}
      {current && (
        <>
          <Disclosure
            title={t('integrations.log.title', { name: account.displayName })}
            headingLevel={3}
          >
            <Deliveries account={account} hook={current} />
          </Disclosure>
          <Actions account={account} set={set} rotate={rotate} />
        </>
      )}
    </Stack>
  );
}

/** The URL and the bearer token, read and edited in place; saving the
 * first URL creates the webhook. */
function Target({
  account,
  current,
  save,
}: {
  account: ExternalAgentRef;
  current: AccountWebhook | null;
  save: ReturnType<typeof useSetAccountWebhook>;
}) {
  const { t } = useTranslation();
  const id = useId();
  const [url, setUrl] = useState(current?.url ?? '');
  const [bearer, setBearer] = useState<BearerEdit>(noBearerEdit);
  const set = current?.bearerTokenSet ?? false;
  return (
    <SettingsSection
      title={t('integrations.account.title')}
      editLabel={t(current ? 'ui.edit' : 'integrations.account.set', { name: account.displayName })}
      saveLabel={t('integrations.save')}
      facts={
        <FactList layout="stacked">
          <Fact label={t('integrations.account.url')} mono>
            {current?.url ?? t('integrations.account.none')}
          </Fact>
          {current && <BearerTokenFact set={set} />}
        </FactList>
      }
      onEdit={() => {
        setUrl(current?.url ?? '');
        setBearer(noBearerEdit);
        save.reset();
      }}
      onSave={(done) => {
        const bearerToken = bearerTokenOf(bearer);
        save.mutate(bearerToken === undefined ? { url } : { url, bearerToken }, {
          onSuccess: done,
        });
      }}
      saving={save.isPending}
    >
      <TextField
        id={`${id}-url`}
        label={t('integrations.account.url')}
        type="url"
        value={url}
        onChange={(event) => {
          setUrl(event.target.value);
        }}
        required
        maxLength={2048}
      />
      <BearerTokenField
        id={id}
        set={set}
        urlChanged={url.trim() !== (current?.url ?? '')}
        value={bearer}
        onChange={setBearer}
      />
      <ErrorText error={save.error} invalid={t('integrations.webhook.invalid')} />
    </SettingsSection>
  );
}

function Deliveries({ account, hook }: { account: ExternalAgentRef; hook: AccountWebhook }) {
  const { t } = useTranslation();
  const log = useAccountWebhookDeliveries(account.id, hook.id);
  return (
    <DeliveryLog label={t('integrations.log.title', { name: account.displayName })} log={log} />
  );
}

/** A new secret where the caller may set the webhook, and deleting it,
 * each after a confirmation. */
function Actions({
  account,
  set,
  rotate,
}: {
  account: ExternalAgentRef;
  set: boolean;
  rotate: ReturnType<typeof useRotateAccountWebhook>;
}) {
  const { t } = useTranslation();
  const remove = useDeleteAccountWebhook(account.id);
  const [asking, setAsking] = useState<'rotate' | 'delete'>();
  const close = () => {
    setAsking(undefined);
  };
  const name = account.displayName;
  return (
    <>
      <Toolbar align="end">
        {set && (
          <Button
            variant="secondary"
            wrap
            onClick={() => {
              setAsking('rotate');
            }}
          >
            {t('integrations.rotate', { name })}
          </Button>
        )}
        <Button
          variant="danger"
          wrap
          onClick={() => {
            setAsking('delete');
          }}
        >
          {t('integrations.account.delete', { name })}
        </Button>
      </Toolbar>
      <ErrorText error={rotate.error} />
      <ErrorText error={remove.error} />
      <RotateSecretDialog
        open={asking === 'rotate'}
        name={name}
        busy={rotate.isPending}
        onConfirm={() => {
          rotate.mutate(undefined, { onSuccess: close });
        }}
        onClose={close}
      />
      <ConfirmDialog
        open={asking === 'delete'}
        tone="danger"
        title={t('integrations.account.delete', { name })}
        body={t('integrations.account.deleteBody')}
        confirmLabel={t('integrations.deleteConfirm')}
        cancelLabel={t('integrations.cancel')}
        busy={remove.isPending}
        onConfirm={() => {
          remove.mutate(undefined, { onSuccess: close });
        }}
        onClose={close}
      />
    </>
  );
}
