// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { IconTile, Pressable } from '@data-insights-ai/ui';
import { Download, FileText, ShieldAlert } from 'lucide-react';
import { useState } from 'react';
import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';

import { regional } from '../../i18n/regional';
import { formatSize } from './format';
import { Lightbox } from './Lightbox';
import { isPdf, PdfCard } from './pdf';
import { type Attachment, contentUrl, thumbnailUrl, unchecked } from './queries';
import './files.css';
import '../chat/chat.css';

/** A message's files: images as previews that open large, PDFs as cards
 * that open in the viewer, everything else as a card to download. Images
 * in the Markdown stay links (Markdown.tsx); only these preview inline. */
export function AttachmentList({ attachments }: { attachments: Attachment[] }) {
  const { t } = useTranslation();
  if (attachments.length === 0) return null;
  // Only a file that can be opened shows as an image; one being checked,
  // blocked or unchecked by the malware scanner shows as a card that says so.
  const shows = (a: Attachment) => a.inline && a.state === 'ready' && !unchecked(a);
  const images = attachments.filter(shows);
  return (
    <ul className="att-list" aria-label={t('attachments.files')}>
      {attachments.map((a) => (
        <li key={a.id}>
          {shows(a) ? (
            <ImagePreview attachment={a} gallery={images} />
          ) : (
            <FileCard attachment={a} />
          )}
        </li>
      ))}
    </ul>
  );
}

/** An image that opens large: a message's preview, among its other images
 * (`gallery`) to page through, or a list's thumbnail (FileRows) with its
 * `className`. The page loads the server's thumbnail, at its size, so the
 * list keeps its place as it loads; the original only opens large. A file
 * from before thumbnails shows its original. */
export function ImagePreview({
  attachment,
  gallery = [attachment],
  className = 'att-image',
}: {
  attachment: Attachment;
  gallery?: Attachment[];
  className?: string;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const small = attachment.thumbnail;
  return (
    <>
      <Pressable
        layout="block"
        className={className}
        aria-label={t('attachments.enlarge', { name: attachment.name })}
        aria-haspopup="dialog"
        onClick={() => {
          setOpen(true);
        }}
      >
        <img
          src={small ? thumbnailUrl(attachment.id) : contentUrl(attachment.id)}
          alt=""
          loading="lazy"
          {...(small ? { width: small.width, height: small.height } : {})}
        />
      </Pressable>
      <Lightbox
        open={open}
        images={gallery.map((g) => ({ src: contentUrl(g.id), name: g.name }))}
        start={Math.max(
          0,
          gallery.findIndex((g) => g.id === attachment.id),
        )}
        onClose={() => {
          setOpen(false);
        }}
      />
    </>
  );
}

/** A file's icon; `lg` as large as a list's thumbnail (FileRows), so the
 * names stand in one column. */
export function FileIcon({ size = 'md' }: { size?: 'md' | 'lg' }) {
  return (
    <IconTile size={size}>
      <FileText aria-hidden />
    </IconTile>
  );
}

/** A file's card: a PDF's opens it in the viewer, any other downloads it;
 * one the malware scanner checks or blocked does neither. */
function FileCard({ attachment }: { attachment: Attachment }) {
  if (attachment.state !== 'ready')
    return (
      <div className="att-card att-card-held">
        <CardFace attachment={attachment} />
      </div>
    );
  if (isPdf(attachment.contentType))
    return (
      <PdfCard attachment={attachment}>
        <CardFace attachment={attachment} />
      </PdfCard>
    );
  return (
    <a className="att-card" href={contentUrl(attachment.id)} download={attachment.name}>
      <CardFace attachment={attachment} />
      <Download className="att-card-icon" aria-hidden />
    </a>
  );
}

function CardFace({ attachment }: { attachment: Attachment }) {
  const { t, i18n } = useTranslation();
  const note = scanNote(attachment, t);
  return (
    <>
      {attachment.state === 'blocked' ? (
        <IconTile size="md">
          <ShieldAlert aria-hidden />
        </IconTile>
      ) : (
        <FileIcon />
      )}
      <span className="att-card-text">
        <span className="att-card-name">{attachment.name}</span>
        <span className="att-card-details">
          {t('attachments.details', {
            size: formatSize(attachment.size, t, regional(i18n.language)),
            type: attachment.contentType,
          })}
        </span>
        {note && <span className="att-card-note">{note}</span>}
      </span>
    </>
  );
}

/** A message's files, among the parts under its text. */
export function MessageAttachments({
  message,
}: {
  message: { attachments: Attachment[]; ciphertext?: string };
}) {
  // An encrypted message's files are encrypted; its body opens them.
  if (message.ciphertext !== undefined) return null;
  return <AttachmentList attachments={message.attachments} />;
}

/** What the malware scanner said of a file that is not simply checked
 * clean, for the reader before a download; undefined otherwise. */
export function scanNote(a: Attachment, t: TFunction): string | undefined {
  if (a.state === 'scanning') return t('attachments.scan.pending');
  if (a.state === 'blocked')
    return a.threat
      ? t('attachments.scan.blocked', { threat: a.threat })
      : t('attachments.scan.blockedUnnamed');
  const why = unchecked(a);
  return why && t(`attachments.scan.${why}`);
}
