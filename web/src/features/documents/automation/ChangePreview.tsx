// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { PartBoundary } from '../../../ui/PartBoundary';
import { type LinkBlocks, Markdown, MarkdownTargets } from '../../chat/markdown';
import { liveBlockAt, LiveBlockToRead } from '../live';

interface Shown {
  id: string;
  text: string;
  /** The conversation of the document. */
  channelId: string;
}

/** The live blocks of a document's Markdown, as the document shows them. */
const liveBlocks = (channelId: string): LinkBlocks => ({
  show: (address) => {
    const live = liveBlockAt(address);
    return (
      live && (
        <PartBoundary>
          <LiveBlockToRead {...live} channelId={channelId} />
        </PartBoundary>
      )
    );
  },
});

/** Blocks of a document as Markdown, as the document shows them. */
export function ChangeText({ id, text, channelId }: Shown) {
  return <Markdown id={id} text={text} linkBlocks={liveBlocks(channelId)} />;
}

/** What a change of a suggestion would write, as it will show. A link's
 * text may say anything, so below stands where each link leads and whom
 * it mentions, for who decides. */
export function ChangePreview(shown: Shown) {
  const { t } = useTranslation();
  return (
    <>
      <ChangeText {...shown} />
      <MarkdownTargets
        text={shown.text}
        label={t('documents.edits.targets')}
        linkBlocks={liveBlocks(shown.channelId)}
      />
    </>
  );
}
