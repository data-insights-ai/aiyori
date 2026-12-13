// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { IconTile, Pressable } from '@data-insights-ai/ui';
import { Download, FileText } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { formatSize } from './format';
import { Lightbox } from './Lightbox';
import { isPdf, PdfCard } from './pdf';
import { type Attachment, contentUrl, thumbnailUrl } from './queries';
import './files.css';
import '../chat/chat.css';

/** A message's files: images as previews that open large, PDFs as cards
 * that open in the viewer, everything else as a card to download. Images
 * in the Markdown stay links (Markdown.tsx); only these preview inline. */
export function AttachmentList({ attachments }: { attachments: Attachment[] }) {
  const { t } = useTranslation();
  if (attachments.length === 0) return null;
  const images = attachments.filter((a) => a.inline);
  return (
    <ul className="att-list" aria-label={t('attachments.files')}>
      {attachments.map((a) => (
        <li key={a.id}>
          {a.inline ? (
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

/** A file's card: a PDF's opens it in the viewer, any other downloads it. */
function FileCard({ attachment }: { attachment: Attachment }) {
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
  return (
    <>
      <FileIcon />
      <span className="att-card-text">
        <span className="att-card-name">{attachment.name}</span>
        <span className="att-card-details">
          {t('attachments.details', {
            size: formatSize(attachment.size, t, i18n.language),
            type: attachment.contentType,
          })}
        </span>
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
