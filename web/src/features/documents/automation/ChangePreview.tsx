// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { Markdown, MarkdownTargets } from '../../chat/markdown';
import { LiveBlockByAddress } from '../live';

/** A live block in the Markdown the server writes: a line of its own that
 * links to its address, maybe in a quote or a list. */
const liveLine = /^[ >]*\[[^\]\n]*\]\(<(aiyori:live\/[^>\n]*)>\)$/m;

interface Shown {
  id: string;
  text: string;
  /** The conversation of the document. */
  channelId: string;
}

/** Blocks of a document as Markdown, its live blocks as the document shows
 * them. */
export function ChangeText({ id, text, channelId }: Shown) {
  // Text and addresses in turn.
  return text.split(liveLine).map((part, i) => {
    const key = `${id}:${String(i)}`;
    if (i % 2 === 1) return <LiveBlockByAddress key={key} address={part} channelId={channelId} />;
    return part.trim() !== '' && <Markdown key={key} id={key} text={part} />;
  });
}

/** What a change of a suggestion would write, as it will show. A link's
 * text may say anything, so below stands where each link leads and whom
 * it mentions, for who decides. */
export function ChangePreview(shown: Shown) {
  const { t } = useTranslation();
  const words = shown.text.split(liveLine).filter((_, i) => i % 2 === 0);
  return (
    <>
      <ChangeText {...shown} />
      <MarkdownTargets text={words.join('\n')} label={t('documents.edits.targets')} />
    </>
  );
}
