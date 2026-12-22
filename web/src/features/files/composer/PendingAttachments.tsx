// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Notice, NoticeText, StatusPill } from '@data-insights-ai/ui';
import { FileText, X } from 'lucide-react';
import type { ComponentProps } from 'react';
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import { formatSize } from '../format';
import type { Draft, DraftFile } from './useDraftAttachments';
import '../files.css';
import '../../chat/chat.css';

const tones: Record<DraftFile['status'], NonNullable<ComponentProps<typeof StatusPill>['tone']>> = {
  uploading: 'neutral',
  ready: 'ok',
  scanning: 'neutral',
  blocked: 'danger',
  plain: 'danger',
  tooLarge: 'danger',
  failed: 'danger',
};

/** The files chosen for the next message, each with its state and a way to take it out. */
export function PendingAttachments({ draft }: { draft: Draft }) {
  const { t, i18n } = useTranslation();
  const plain = draft.files.filter((f) => f.status === 'plain').map((f) => f.name);
  return (
    <>
      {draft.files.length > 0 && (
        <ul className="att-pending" aria-label={t('attachments.pending')} aria-live="polite">
          {draft.files.map((file) => (
            <li key={file.key} className="att-chip">
              <FileText className="att-chip-icon" aria-hidden />
              <span className="att-chip-name">{file.name}</span>
              <span className="att-chip-size">
                {formatSize(file.size, t, regional(i18n.language))}
              </span>
              <StatusPill tone={tones[file.status]}>
                {t(`attachments.status.${file.status}`)}
              </StatusPill>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                iconOnly
                aria-label={t('attachments.remove', { name: file.name })}
                title={t('attachments.remove', { name: file.name })}
                onClick={() => {
                  draft.remove(file.key);
                }}
              >
                <X aria-hidden />
              </Button>
            </li>
          ))}
        </ul>
      )}
      {draft.held && (
        <div role="alert" className="att-note">
          <Notice tone="danger" variant="line">
            <NoticeText>
              {plain.length > 0
                ? t('attachments.heldPlain', {
                    count: plain.length,
                    files: new Intl.ListFormat(regional(i18n.language)).format(plain),
                  })
                : t('attachments.held')}
            </NoticeText>
          </Notice>
        </div>
      )}
      {draft.tooMany && (
        <div role="alert" className="att-note">
          <Notice tone="warn" variant="line">
            <NoticeText>{t('attachments.tooMany', { max: draft.maxFiles })}</NoticeText>
          </Notice>
        </div>
      )}
    </>
  );
}
