// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  ConfirmDialog,
  Panel,
  RecordDetail,
  Select,
  Stack,
  Switch,
} from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import { useTimeZone } from '../../people';
import { zoned } from '../../../ui/when';

import { Collection, RecordRow, useOpened } from '../../../ui/lists/collection';
import { DangerPanel, SideDialog } from '../../../ui/page/dialogs';
import { ErrorText } from '../../../ui/ErrorText';
import {
  type PushDelay,
  type StoredSubscription,
  useDeliveryOptions,
  usePush,
  usePushDelay,
  useTestPush,
  useAddThisBrowser,
  useRemoveSubscription,
  useSubscriptions,
  useThisBrowser,
} from '../delivery';
import { pushNeedsHomeScreen } from '../../../app/platform';
import { HomeScreenSteps } from '../hints';
import { pushSupported } from '../browserPush';
import type { NotificationSettings } from '../../notify';
import './push.css';

/** Web push while the person is not using Aiyori: the switch, and the browsers that get
 * it, this one marked. */
export function PushPanel({ settings }: { settings: NotificationSettings }) {
  const { t } = useTranslation();
  const options = useDeliveryOptions().data;
  return (
    <Panel title={t('notify.push.title')} heading={3}>
      {!options ? null : !options.push ? (
        <p>{t('notify.push.unavailable')}</p>
      ) : (
        <PushControls settings={settings} publicKey={options.publicKey ?? ''} />
      )}
    </Panel>
  );
}

function PushControls({
  settings,
  publicKey,
}: {
  settings: NotificationSettings;
  publicKey: string;
}) {
  const { t } = useTranslation();
  const id = useId();
  const push = usePush();
  return (
    <Stack>
      {pushNeedsHomeScreen() && (
        <section className="home-screen-help" aria-label={t('notify.homeScreen.title')}>
          <p>{t('notify.homeScreen.why')}</p>
          <HomeScreenSteps />
        </section>
      )}
      <Switch
        id={`${id}-push`}
        on={settings.push}
        onToggle={(on) => {
          push.mutate(on);
        }}
        title={t('notify.push.switch')}
        description={t('notify.push.hint')}
        layout="row"
        disabled={push.isPending}
      />
      <ErrorText error={push.error} />
      <DelayChoice delay={settings.pushDelay} />
      <Browsers publicKey={publicKey} />
      <TestPush />
    </Stack>
  );
}

const delays: PushDelay[] = ['immediately', 'twoMinutes', 'fiveMinutes'];

/** How long what notifies the person may stay unread while they use
 * Aiyori before it goes to all their browsers, their phone among them. */
function DelayChoice({ delay }: { delay: PushDelay }) {
  const { t } = useTranslation();
  const id = useId();
  const change = usePushDelay();
  return (
    <Stack gap={8}>
      <Select
        id={`${id}-delay`}
        label={t('notify.push.delay')}
        mono={false}
        value={delay}
        disabled={change.isPending}
        onChange={(e) => {
          change.mutate(e.target.value as PushDelay);
        }}
      >
        {delays.map((d) => (
          <option key={d} value={d}>
            {t(`notify.push.delays.${d}`)}
          </option>
        ))}
      </Select>
      <p className="hint">{t('notify.push.delayHint')}</p>
      <ErrorText error={change.error} />
    </Stack>
  );
}

/** Sends a test notification to every browser now and says how each went,
 * so the person sees which device alerts. */
function TestPush() {
  const { t } = useTranslation();
  const subscriptions = useSubscriptions();
  const test = useTestPush();
  // The browsers' names as they were sent to: an expired one is removed.
  const [names, setNames] = useState(new Map<string, string>());
  const name = (id: string) => names.get(id) ?? '';
  return (
    <Stack gap={8}>
      <div>
        <Button
          variant="secondary"
          disabled={test.isPending || subscriptions.data?.length === 0}
          onClick={() => {
            setNames(new Map(subscriptions.data?.map((x) => [x.id, new URL(x.endpoint).host])));
            test.mutate();
          }}
        >
          {t('notify.push.test')}
        </Button>
      </div>
      <ErrorText error={test.error} limited={t('notify.push.testLimited')} />
      {test.data && (
        <ul role="status" aria-label={t('notify.push.testResults')}>
          {test.data.map((r) => (
            <li key={r.subscriptionId}>
              {t(`notify.push.tested.${r.status}`, { name: name(r.subscriptionId) })}
            </li>
          ))}
        </ul>
      )}
    </Stack>
  );
}

/** The browsers that get push: a collection whose action adds this one,
 * each opening with its removal. */
function Browsers({ publicKey }: { publicKey: string }) {
  const { t, i18n } = useTranslation();
  const zone = useTimeZone();
  const subscriptions = useSubscriptions();
  const mine = useThisBrowser();
  const add = useAddThisBrowser(publicKey);
  const opened = useOpened<string>();
  const supported = pushSupported();
  const known = subscriptions.data?.some((s) => s.endpoint === mine.data?.endpoint) === true;
  const label = (s: StoredSubscription) => {
    const host = new URL(s.endpoint).host;
    return s.endpoint === mine.data?.endpoint ? t('notify.push.thisBrowser', { host }) : host;
  };
  const renewed = (s: StoredSubscription) =>
    t('notify.push.renewed', {
      date: new Date(s.renewedAt).toLocaleDateString(regional(i18n.language), zoned(zone)),
    });
  const open = subscriptions.data?.find((s) => s.id === opened.opened);
  return (
    <Stack gap={16}>
      {add.data === null && <p role="status">{t('notify.push.denied')}</p>}
      <Collection
        error={<ErrorText error={add.error ?? subscriptions.error} />}
        title={t('notify.push.browsers')}
        {...(supported || pushNeedsHomeScreen() ? {} : { note: t('notify.push.unsupported') })}
        newLabel={t('notify.push.add')}
        onNew={
          supported && !known && !add.isPending
            ? () => {
                add.mutate();
              }
            : undefined
        }
        pending={subscriptions.isPending}
        empty={
          subscriptions.data?.length === 0 && {
            title: t('notify.push.none'),
            body: t('notify.push.noneBody'),
          }
        }
      >
        {subscriptions.data?.map((s) => (
          <RecordRow
            key={s.id}
            title={label(s)}
            onOpen={() => {
              opened.open(s.id);
            }}
          >
            <RecordDetail>{renewed(s)}</RecordDetail>
          </RecordRow>
        ))}
      </Collection>
      {open && (
        <BrowserDialog
          name={label(open)}
          renewed={renewed(open)}
          id={open.id}
          onClose={opened.close}
        />
      )}
    </Stack>
  );
}

/** One browser: when it was last seen, and its removal. */
function BrowserDialog({
  name,
  renewed,
  id,
  onClose,
}: {
  name: string;
  renewed: string;
  id: string;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const remove = useRemoveSubscription();
  const [asking, setAsking] = useState(false);
  return (
    <SideDialog title={name} eyebrow={t('notify.push.browser')} onClose={onClose}>
      <Stack gap={16}>
        <p>{renewed}</p>
        <DangerPanel
          actions={[
            {
              title: t('notify.push.removeFor', { name }),
              body: t('notify.push.removeBody'),
              onClick: () => {
                setAsking(true);
              },
            },
          ]}
        >
          <ErrorText error={remove.error} />
        </DangerPanel>
      </Stack>
      <ConfirmDialog
        open={asking}
        tone="danger"
        title={t('notify.push.removeFor', { name })}
        body={t('notify.push.removeBody')}
        confirmLabel={t('notify.push.remove')}
        cancelLabel={t('ui.cancel')}
        busy={remove.isPending}
        onConfirm={() => {
          remove.mutate(id, {
            onSuccess: onClose,
            onSettled: () => {
              setAsking(false);
            },
          });
        }}
        onClose={() => {
          setAsking(false);
        }}
      />
    </SideDialog>
  );
}
