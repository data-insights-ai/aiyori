// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { TextLink } from '@data-insights-ai/ui';
import { FileText } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { type Message, useChannel } from '../../chat';
import { useHasDrive, useDriveFile } from './driveQueries';
import { driveFileIds } from './driveLinks';
import './drive.css';

/** The cards of the Google Drive files a message links to, each read for
 * the reader in their name (getDriveFile): its name, owner and last
 * change. A reader who cannot open a file, or reads no Drive, sees the
 * plain link the text has; so does everyone in an end-to-end encrypted
 * conversation. */
export function DriveCards({ message }: { message: Message }) {
  const { t } = useTranslation();
  const ids = driveFileIds(message.markdown);
  const reads = useHasDrive();
  // An end-to-end encrypted conversation tells the server none of its
  // links (ADR 0006).
  const encrypted = useChannel(message.channelId).data?.encrypted ?? true;
  if (ids.length === 0 || !reads || encrypted) return null;
  return (
    <ul className="link-cards" aria-label={t('google.drive.cards')}>
      {ids.map((id) => (
        <DriveCard key={id} id={id} />
      ))}
    </ul>
  );
}

function DriveCard({ id }: { id: string }) {
  const { t, i18n } = useTranslation();
  const file = useDriveFile(id).data;
  if (!file) return null;
  const changed = new Intl.DateTimeFormat(i18n.language, { dateStyle: 'medium' }).format(
    new Date(file.modifiedAt),
  );
  return (
    <li className="link-card">
      <FileText aria-hidden className="drive-card-icon" />
      <div className="link-card-text">
        <TextLink href={file.link} target="_blank" rel="noopener noreferrer">
          {file.name}
        </TextLink>
        <span className="drive-card-meta">
          {file.owner
            ? t('google.drive.byOwner', { owner: file.owner, date: changed })
            : t('google.drive.changed', { date: changed })}
        </span>
      </div>
    </li>
  );
}
