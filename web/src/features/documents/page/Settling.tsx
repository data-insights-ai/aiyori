// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  ConfirmDialog,
  Notice,
  NoticeAction,
  NoticeBody,
  NoticeTitle,
  Stack,
} from '@data-insights-ai/ui';
import { useMutation } from '@tanstack/react-query';
import { useNavigate } from '@tanstack/react-router';
import type { TFunction } from 'i18next';
import { type ReactNode, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText, failedChange } from '../../../ui/ErrorText';
import { SideDialog } from '../../../ui/page/dialogs';
import { useChannel } from '../../chat';
import { useMe } from '../../identity';
import { useNames } from '../../people/directory';
import { useDateTime } from '../../people/preferences';
import { documentLink, useMayCreateDocuments } from '../channel';
import { type OpenDocument, useCreateSealed, useSealedChange } from '../encrypted';
import type { Contest, Option, Shown, Stop } from '../sealed';
import { VersionText } from '../versions';
import './settling.css';

interface Parts {
  open: OpenDocument;
  shown: Shown;
  writes: boolean;
  /** Starts from the newest text sealed, on the person's word. */
  onStartAnew: () => Promise<void>;
}

/** What keeps this device from following a sealed document, and what the
 * person can do: members' devices hold different texts and one is chosen
 * for all; an entry this device does not take; or nothing it can open yet.
 * Also what they should know while it goes on. */
export function Settling(p: Parts) {
  const { t } = useTranslation();
  const { phase, contest, stop, stood, dropped } = p.shown;
  return (
    <>
      {phase === 'waiting' && !stood && (
        <Line title={t('documents.encrypted.waiting')}>{t('documents.encrypted.waitingBody')}</Line>
      )}
      {contest && <Choice {...p} contest={contest} />}
      {!contest && stop && <Stopped {...p} stop={stop} />}
      {!stop && !contest && stood?.split && <WasSplit open={p.open} stop={stood.split} />}
      {dropped.length > 0 && <Dropped by={dropped.map((d) => d.by)} />}
    </>
  );
}

function Line({
  title,
  children,
  action,
}: {
  title: ReactNode;
  children?: ReactNode;
  action?: ReactNode;
}) {
  return (
    <Notice variant="line" tone="warn">
      <NoticeTitle>{title}</NoticeTitle>
      {children && <NoticeBody>{children}</NoticeBody>}
      {action && <NoticeAction>{action}</NoticeAction>}
    </Notice>
  );
}

/** Why this device stopped, in words. */
function useWhy() {
  const { t } = useTranslation();
  const nameOf = useNames();
  return ({ why, by }: Stop) =>
    t(`documents.encrypted.why.${why}`, {
      name: by === undefined ? t('documents.encrypted.someone') : nameOf(by),
    });
}

function stoppedBody(t: TFunction, why: Stop['why'], name: string | undefined) {
  if (name !== undefined) return t('documents.encrypted.senderBody', { name });
  return t(
    why === 'deleted' ? 'documents.encrypted.deletedBody' : 'documents.encrypted.stoppedBody',
  );
}

function Stopped({ stop, onStartAnew }: Parts & { stop: Stop }) {
  const { t } = useTranslation();
  const why = useWhy();
  const nameOf = useNames();
  const [asking, setAsking] = useState(false);
  const anew = useMutation({ mutationFn: onStartAnew });
  const reload = stop.why === 'outdated';
  // Of another's key: their changes can be kept, by trusting it.
  const whose = stop.why === 'sender' && stop.by !== undefined ? nameOf(stop.by) : undefined;
  return (
    <Line
      title={why(stop)}
      action={
        <Button
          variant="secondary"
          size="sm"
          onClick={() => {
            if (reload) window.location.reload();
            else setAsking(true);
          }}
        >
          {t(reload ? 'ui.reload' : 'documents.encrypted.startAnew')}
        </Button>
      }
    >
      {!reload && stoppedBody(t, stop.why, whose)}
      <ConfirmDialog
        open={asking}
        title={
          whose === undefined
            ? t('documents.encrypted.startAnewTitle')
            : t('documents.encrypted.senderAnewTitle', { name: whose })
        }
        body={
          whose === undefined
            ? t('documents.encrypted.startAnewBody')
            : t('documents.encrypted.senderAnewBody', { name: whose })
        }
        confirmLabel={t('documents.encrypted.startAnew')}
        cancelLabel={t('ui.cancel')}
        busy={anew.isPending}
        {...failedChange(anew.error, t)}
        onConfirm={() => {
          anew.mutate(undefined, {
            onSuccess: () => {
              setAsking(false);
            },
          });
        }}
        onClose={() => {
          setAsking(false);
        }}
      />
    </Line>
  );
}

/** The texts members' devices hold, to choose the one everyone goes on
 * with. */
function Choice({ open, shown, contest, writes }: Parts & { contest: Contest }) {
  const { t } = useTranslation();
  const nameOf = useNames();
  const edited = [...shown.editors].map(([by, count]) =>
    t('documents.encrypted.edits', {
      count,
      name: by === undefined ? t('documents.encrypted.someone') : nameOf(by),
    }),
  );
  const settle = useSealedChange((hash: string) => open.text.settle(hash));
  return (
    <Line title={t('documents.encrypted.differ')}>
      <Stack gap={8}>
        <span>{t(writes ? 'documents.encrypted.choose' : 'documents.encrypted.chooseOthers')}</span>
        {edited.length > 0 && (
          <span>{t('documents.encrypted.since', { edits: edited.join(', ') })}</span>
        )}
        <ul className="document-texts" aria-label={t('documents.encrypted.texts')}>
          {contest.options.map((o) => (
            <OneText
              key={o.hash}
              option={o}
              channelId={open.of.channelId}
              use={
                writes && o.text
                  ? {
                      go: () => {
                        settle.mutate(o.hash);
                      },
                      busy: settle.isPending,
                    }
                  : undefined
              }
            />
          ))}
        </ul>
        <ErrorText error={settle.error} />
        {writes && <KeepMine open={open} shown={shown} />}
      </Stack>
    </Line>
  );
}

function OneText({
  option,
  channelId,
  use,
}: {
  option: Option;
  channelId: string;
  use: { go: () => void; busy: boolean } | undefined;
}) {
  const { t } = useTranslation();
  const [reading, setReading] = useState(false);
  const me = useMe().data?.id;
  const nameOf = useNames();
  const date = useDateTime();
  const { by, at, text } = option;
  const name = by === undefined ? t('documents.encrypted.someone') : nameOf(by);
  const label =
    by !== undefined && by === me
      ? t('documents.encrypted.mine')
      : t('documents.encrypted.textOf', { name, date: date(at) });
  return (
    <li>
      <span>{label}</span>
      {!text && <span className="hint">{t('documents.encrypted.unreadable')}</span>}
      {text && (
        <Button
          variant="ghost"
          size="sm"
          aria-label={t('documents.encrypted.readNamed', { text: label })}
          onClick={() => {
            setReading(true);
          }}
        >
          {t('documents.encrypted.read')}
        </Button>
      )}
      {use && (
        <Button
          variant="secondary"
          size="sm"
          loading={use.busy}
          aria-label={t('documents.encrypted.useNamed', { text: label })}
          onClick={use.go}
        >
          {t('documents.encrypted.use')}
        </Button>
      )}
      {reading && text && (
        <SideDialog
          title={text.title}
          size="lg"
          onClose={() => {
            setReading(false);
          }}
        >
          <VersionText
            channelId={channelId}
            content={text.doc.toJSON() as Record<string, unknown>}
            label={label}
          />
        </SideDialog>
      )}
    </li>
  );
}

/** Keeps the text of this device, with the edits not sent yet, as a
 * document of its own, whichever is chosen, for whom the workspace lets
 * create one. */
function KeepMine({ open, shown }: { open: OpenDocument; shown: Shown }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const create = useCreateSealed(open.of.channelId);
  const may = useMayCreateDocuments(useChannel(open.of.channelId).data);
  const text = shown.stood?.held.text;
  if (!text || !may) return null;
  return (
    <span>
      <Button
        variant="ghost"
        size="sm"
        wrap
        loading={create.isPending}
        onClick={() => {
          const doc = open.onScreen?.() ?? text.doc;
          create.mutate(
            { title: text.title, doc },
            { onSuccess: (made) => void navigate(documentLink(made)) },
          );
        }}
      >
        {t('documents.encrypted.keepMine')}
      </Button>
      <ErrorText error={create.error} />
    </span>
  );
}

/** The document had split, or a text was taken on a member's word: said
 * until read. */
function WasSplit({ open, stop }: { open: OpenDocument; stop: Stop }) {
  const { t } = useTranslation();
  const why = useWhy();
  const nameOf = useNames();
  const trusted = stop.why === 'closed';
  return (
    <Line
      title={
        trusted
          ? t('documents.encrypted.trusted', {
              name: stop.by === undefined ? t('documents.encrypted.someone') : nameOf(stop.by),
            })
          : why(stop)
      }
      action={
        <Button variant="secondary" size="sm" onClick={() => void open.text.acknowledge()}>
          {t('documents.encrypted.understood')}
        </Button>
      }
    >
      {!trusted && t('documents.encrypted.wasSplit')}
    </Line>
  );
}

function Dropped({ by }: { by: (string | undefined)[] }) {
  const { t } = useTranslation();
  const nameOf = useNames();
  const names = [...new Set(by)].map((b) =>
    b === undefined ? t('documents.encrypted.someone') : nameOf(b),
  );
  return (
    <Line title={t('documents.encrypted.dropped', { count: by.length, names: names.join(', ') })} />
  );
}
