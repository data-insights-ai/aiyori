// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  ConfirmDialog,
  Disclosure,
  Fact,
  FactList,
  Notice,
  NoticeAction,
  NoticeBody,
  NoticeText,
  NoticeTitle,
  Stack,
  Switch,
  Tag,
  TagList,
  Toolbar,
} from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { DangerPanel, SideDialog } from '../../../ui/page/dialogs';
import { SettingsSection } from '../../../ui/page/settings';
import { ErrorText } from '../../../ui/ErrorText';
import {
  BearerTokenFact,
  DeliveryLog,
  IssuedSecret,
  noBearerEdit,
  RotateSecretDialog,
  TriggerAgentFact,
  webhookSecrets,
  parseWords,
  useDeleteWebhook,
  useResumeWebhook,
  useRotateWebhook,
  useUpdateWebhook,
  useWebhookDeliveries,
  type Webhook,
} from '..';
import { useMe } from '../../identity';
import {
  bearerOfTarget,
  TargetFields,
  type SavedTarget,
  type Target as TargetValue,
} from './NewWebhookDialog';

/** One webhook, opened from its row: what it is, an outgoing one's
 * settings (edited in place) and delivery log, a new secret and deleting it. */
export function WebhookDialog({ hook, onClose }: { hook: Webhook; onClose: () => void }) {
  const { t } = useTranslation();
  const rotate = useRotateWebhook(hook.channelId);
  const remove = useDeleteWebhook(hook.channelId);
  const outgoing = hook.kind === 'outgoing';
  return (
    <SideDialog
      size={outgoing ? 'lg' : 'md'}
      eyebrow={t(`integrations.webhook.${hook.kind}`)}
      title={hook.name}
      {...(hook.url ? { lede: hook.url } : {})}
      onClose={onClose}
    >
      <Stack gap={24}>
        {hook.privileged && <p className="hint">{t('integrations.webhook.privileged')}</p>}
        {hook.pausedAt !== undefined && <Paused hook={hook} />}
        {rotate.data && <IssuedSecret name={hook.name} {...webhookSecrets(rotate.data)} />}
        <Target hook={hook} />
        {!outgoing && <Overrides hook={hook} />}
        {(outgoing || hook.url !== undefined) && (
          <Disclosure title={t('integrations.log.title', { name: hook.name })} headingLevel={3}>
            <Deliveries hook={hook} />
          </Disclosure>
        )}
        <SecretActions hook={hook} rotate={rotate} remove={remove} onDeleted={onClose} />
      </Stack>
    </SideDialog>
  );
}

/** A paused webhook says why and resumes on the caller's access. */
function Paused({ hook }: { hook: Webhook }) {
  const { t } = useTranslation();
  const resume = useResumeWebhook(hook.channelId);
  return (
    <Notice variant="line" tone="warn">
      <NoticeText>
        <NoticeTitle>{t('integrations.webhook.paused')}</NoticeTitle>
        <NoticeBody>{t('integrations.webhook.pausedBody')}</NoticeBody>
        <ErrorText error={resume.error} />
      </NoticeText>
      <NoticeAction>
        <Button
          variant="secondary"
          loading={resume.isPending}
          onClick={() => {
            resume.mutate(hook.id);
          }}
        >
          {t('integrations.webhook.resume')}
        </Button>
      </NoticeAction>
    </Notice>
  );
}

function Deliveries({ hook }: { hook: Webhook }) {
  const { t } = useTranslation();
  const log = useWebhookDeliveries(hook.id);
  return <DeliveryLog label={t('integrations.log.title', { name: hook.name })} log={log} />;
}

/** An outgoing webhook's URL and trigger words, or an incoming one's
 * action URL, read and edited in place. */
function Target({ hook }: { hook: Webhook }) {
  const { t } = useTranslation();
  const id = useId();
  const update = useUpdateWebhook(hook.channelId);
  const admin = useMe().data?.role === 'admin';
  const outgoing = hook.kind === 'outgoing';
  const current: TargetValue = {
    url: hook.url ?? '',
    words: hook.triggerWords.join(', '),
    bearer: noBearerEdit,
  };
  const [value, setValue] = useState(current);
  const saved: SavedTarget = {
    url: hook.url ?? '',
    bearerTokenSet: hook.bearerTokenSet,
    locked: hook.privileged && !admin,
  };
  const bearer = bearerOfTarget(hook.kind, value, saved);
  return (
    <SettingsSection
      title={t('integrations.webhook.settings')}
      saveLabel={t('integrations.save')}
      facts={
        <>
          <FactList layout="stacked">
            <Fact
              label={t(outgoing ? 'integrations.webhook.url' : 'integrations.webhook.actionUrl')}
              mono
            >
              {hook.url ?? '—'}
            </Fact>
            {hook.url !== undefined && <BearerTokenFact set={hook.bearerTokenSet} />}
            {outgoing && (
              <Fact label={t('integrations.webhook.words')}>
                {hook.triggerWords.length > 0 ? (
                  <TagList>
                    {hook.triggerWords.map((w) => (
                      <Tag key={w} mono>
                        {w}
                      </Tag>
                    ))}
                  </TagList>
                ) : (
                  '—'
                )}
              </Fact>
            )}
            {outgoing && <TriggerAgentFact accountId={hook.accountId} />}
          </FactList>
        </>
      }
      onEdit={() => {
        setValue(current);
        update.reset();
      }}
      onSave={(done) => {
        update.mutate(
          {
            webhookId: hook.id,
            change: outgoing
              ? { url: value.url, triggerWords: parseWords(value.words), ...bearer }
              : { url: value.url, ...bearer },
          },
          { onSuccess: done },
        );
      }}
      saving={update.isPending}
    >
      <TargetFields id={id} kind={hook.kind} value={value} onChange={setValue} saved={saved} />
      <ErrorText error={update.error} invalid={t('integrations.webhook.invalid')} />
    </SettingsSection>
  );
}

/** Rotating and deleting, each after a confirmation. Only an admin
 * rotates a privileged webhook's secret: the new token carries its rights. */
function SecretActions({
  hook,
  rotate,
  remove,
  onDeleted,
}: {
  hook: Webhook;
  rotate: ReturnType<typeof useRotateWebhook>;
  remove: ReturnType<typeof useDeleteWebhook>;
  onDeleted: () => void;
}) {
  const { t } = useTranslation();
  const [asking, setAsking] = useState<'rotate' | 'delete'>();
  const admin = useMe().data?.role === 'admin';
  const close = () => {
    setAsking(undefined);
  };
  return (
    <>
      {(!hook.privileged || admin) && (
        <Toolbar align="end">
          <Button
            variant="secondary"
            onClick={() => {
              setAsking('rotate');
            }}
          >
            {t('integrations.rotate', { name: hook.name })}
          </Button>
        </Toolbar>
      )}
      <ErrorText error={rotate.error} />
      <DangerPanel
        actions={[
          {
            title: t('integrations.delete', { name: hook.name }),
            body: t('integrations.webhook.deleteBody'),
            onClick: () => {
              setAsking('delete');
            },
          },
        ]}
      >
        <ErrorText error={remove.error} />
      </DangerPanel>
      <RotateSecretDialog
        open={asking === 'rotate'}
        name={hook.name}
        body={hook.kind === 'incoming' ? t('integrations.webhook.rotateIncoming') : undefined}
        busy={rotate.isPending}
        onConfirm={() => {
          rotate.mutate(hook.id, { onSuccess: close });
        }}
        onClose={close}
      />
      <ConfirmDialog
        open={asking === 'delete'}
        tone="danger"
        title={t('integrations.deleteTitle', { name: hook.name })}
        body={t('integrations.webhook.deleteBody')}
        confirmLabel={t('integrations.deleteConfirm')}
        cancelLabel={t('integrations.cancel')}
        busy={remove.isPending}
        onConfirm={() => {
          remove.mutate(hook.id, { onSuccess: onDeleted });
        }}
        onClose={close}
      />
    </>
  );
}

/** Whether an incoming webhook's messages may name the display name and
 * emoji they show under (username, icon_emoji), saved as it changes. */
function Overrides({ hook }: { hook: Webhook }) {
  const { t } = useTranslation();
  const id = useId();
  const update = useUpdateWebhook(hook.channelId);
  return (
    <Stack gap={8}>
      <Switch
        id={`${id}-overrides`}
        on={hook.allowOverrides}
        onToggle={(on) => {
          update.mutate({ webhookId: hook.id, change: { allowOverrides: on } });
        }}
        title={t('integrations.webhook.overrides')}
        description={t('integrations.webhook.overridesHint')}
        layout="row"
      />
      <ErrorText error={update.error} />
    </Stack>
  );
}
