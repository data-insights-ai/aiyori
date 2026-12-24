// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { Markdown, MarkdownTargets } from '../../chat/markdown';

/** What a change of a suggestion would write, as it will show. A link's
 * text may say anything, so below stands where each link leads and whom
 * it mentions, for who decides. */
export function ChangePreview({ id, text }: { id: string; text: string }) {
  const { t } = useTranslation();
  return (
    <>
      <Markdown id={id} text={text} />
      <MarkdownTargets text={text} label={t('documents.edits.targets')} />
    </>
  );
}
