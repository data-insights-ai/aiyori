// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, EmptyState, Loading, RecordDetail } from '@data-insights-ai/ui';
import { ArrowLeft, X } from 'lucide-react';
import { type ReactNode, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { ErrorText } from '../../../ui/ErrorText';
import { RecordRow } from '../../../ui/lists/collection';
import { AutoLoad } from '../../../ui/lists/LoadMore';
import { useNames } from '../../people/directory';
import { useDateTime } from '../../people/preferences';
import { EditList } from '../automation';
import type { Document } from '../queries';
import { useRestoreVersion, useVersion, useVersions } from './queries';
import { VersionText } from './VersionText';

type Version = components['schemas']['DocumentVersion'];

/** The versions of a document beside its text: the list, and the one
 * chosen as it read then, which whoever writes there may restore. */
export function VersionsPane({
  document,
  writes,
  onClose,
}: {
  document: Document;
  writes: boolean;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const [chosen, setChosen] = useState<Version>();
  const at = useDateTime();
  const by = useAuthors();
  const back = () => {
    setChosen(undefined);
  };
  return (
    <section className="chat-pane chat-thread" aria-labelledby="versions-title">
      <PaneHead
        // The heading takes the focus as the pane changes.
        key={chosen?.version ?? 0}
        title={chosen ? at(chosen.createdAt) : t('documents.versions.title')}
        lede={chosen && by(chosen)}
        back={chosen && { label: t('documents.versions.all'), go: back }}
        onClose={onClose}
      />
      {chosen ? (
        <OneVersion document={document} version={chosen} writes={writes} onRestored={back} />
      ) : (
        <VersionList
          documentId={document.id}
          writes={writes}
          at={at}
          by={by}
          onChoose={setChosen}
        />
      )}
    </section>
  );
}

function PaneHead({
  title,
  lede,
  back,
  onClose,
}: {
  title: string;
  lede: ReactNode;
  back: { label: string; go: () => void } | undefined;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    heading.current?.focus();
  }, []);
  return (
    <header className="chat-head">
      {back && (
        <Button
          variant="ghost"
          size="sm"
          iconOnly
          aria-label={back.label}
          title={back.label}
          onClick={back.go}
        >
          <ArrowLeft aria-hidden />
        </Button>
      )}
      <div className="chat-head-text">
        <h2 id="versions-title" className="chat-title" ref={heading} tabIndex={-1}>
          {title}
        </h2>
        {lede && <p className="chat-topic">{lede}</p>}
      </div>
      <Button
        variant="ghost"
        size="sm"
        iconOnly
        aria-label={t('ui.close')}
        title={t('ui.close')}
        onClick={onClose}
      >
        <X aria-hidden />
      </Button>
    </header>
  );
}

function VersionList({
  documentId,
  writes,
  at,
  by,
  onChoose,
}: {
  documentId: string;
  writes: boolean;
  at: (date: string) => string;
  by: (version: Version) => string;
  onChoose: (version: Version) => void;
}) {
  const { t } = useTranslation();
  const list = useVersions(documentId);
  const items = list.data?.pages.flatMap((p) => p.items) ?? [];
  return (
    <div className="document-versions">
      <EditList documentId={documentId} writes={writes} />
      <ErrorText error={list.error} />
      {list.isPending && <Loading label={t('ui.loading')} />}
      {list.isSuccess && items.length === 0 && (
        <EmptyState title={t('documents.versions.none')} body={t('documents.versions.noneBody')} />
      )}
      <div>
        {items.map((v) => (
          <RecordRow
            key={v.version}
            title={at(v.createdAt)}
            onOpen={() => {
              onChoose(v);
            }}
          >
            <RecordDetail>{by(v)}</RecordDetail>
          </RecordRow>
        ))}
      </div>
      <AutoLoad list={list} />
    </div>
  );
}

function OneVersion({
  document,
  version,
  writes,
  onRestored,
}: {
  document: Document;
  version: Version;
  writes: boolean;
  onRestored: () => void;
}) {
  const { t } = useTranslation();
  const at = useDateTime();
  const text = useVersion(document.id, version.version);
  const restore = useRestoreVersion(document.id);
  return (
    <>
      {writes && (
        <div className="document-version-action">
          <Button
            size="sm"
            loading={restore.isPending}
            onClick={() => {
              restore.mutate(version.version, { onSuccess: onRestored });
            }}
          >
            {t('documents.versions.restore')}
          </Button>
          <span className="hint">{t('documents.versions.restoreHint')}</span>
        </div>
      )}
      <ErrorText error={text.error ?? restore.error} inset="surface" />
      {text.isPending && <Loading label={t('ui.loading')} inset="surface" />}
      {text.data && (
        <div className="document-scroll">
          <VersionText
            channelId={document.channelId}
            content={text.data.content ?? {}}
            label={t('documents.versions.text', { date: at(version.createdAt) })}
          />
        </div>
      )}
    </>
  );
}

/** Who changed the text since the version before. */
function useAuthors() {
  const { t } = useTranslation();
  const nameOf = useNames();
  return (v: Version) =>
    v.authors.length === 0
      ? t('documents.versions.byNobody')
      : t('documents.versions.by', { names: v.authors.map(nameOf).join(', ') });
}
