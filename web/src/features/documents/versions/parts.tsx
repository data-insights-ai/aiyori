// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, EmptyState, Loading, RecordDetail } from '@data-insights-ai/ui';
import { ArrowLeft, X } from 'lucide-react';
import { type ReactNode, useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { ErrorText } from '../../../ui/ErrorText';
import { RecordRow } from '../../../ui/lists/collection';
import { useDateTime } from '../../people/preferences';
import { VersionText } from './VersionText';

export type Version = components['schemas']['DocumentVersion'];

export function PaneHead({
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

/** The versions, once read, newest first. */
export function VersionRows<V extends Version>({
  above,
  items,
  error,
  noneBody,
  by,
  onChoose,
  children,
}: {
  above?: ReactNode;
  items: V[] | undefined;
  error: Error | null;
  noneBody: string;
  by: (version: V) => string;
  onChoose: (version: V) => void;
  children?: ReactNode;
}) {
  const { t } = useTranslation();
  const at = useDateTime();
  return (
    <div className="document-versions">
      {above}
      <ErrorText error={error} />
      {!items && !error && <Loading label={t('ui.loading')} />}
      {items?.length === 0 && <EmptyState title={t('documents.versions.none')} body={noneBody} />}
      <div>
        {items?.map((v) => (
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
      {children}
    </div>
  );
}

/** One version as it read then, and for who writes the way back to it. */
export function VersionShown({
  channelId,
  version,
  content,
  error,
  restore,
}: {
  channelId: string;
  version: Version;
  /** Undefined while it loads. */
  content: Record<string, unknown> | undefined;
  error: Error | null;
  restore: { go: () => void; busy: boolean; error: Error | null } | undefined;
}) {
  const { t } = useTranslation();
  const at = useDateTime();
  return (
    <>
      {restore && (
        <div className="document-version-action">
          <Button size="sm" loading={restore.busy} onClick={restore.go}>
            {t('documents.versions.restore')}
          </Button>
          <span className="hint">{t('documents.versions.restoreHint')}</span>
        </div>
      )}
      <ErrorText error={error ?? restore?.error ?? null} inset="surface" />
      {!content && !error && <Loading label={t('ui.loading')} inset="surface" />}
      {content && (
        <div className="document-scroll">
          <VersionText
            channelId={channelId}
            content={content}
            label={t('documents.versions.text', { date: at(version.createdAt) })}
          />
        </div>
      )}
    </>
  );
}
