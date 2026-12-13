// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Editor } from '@tiptap/core';
import { Plus } from 'lucide-react';
import { type ReactNode, useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ToolSheet } from '../../../ui/composerTools';
import { ComposerPanel, focusFieldAfter } from './ComposerPanel';
import './composer.css';

/**
 * The composer's "+", at the pill's start: it opens what adds to the
 * message (files, a time to send it, a priority, a revision), each a row
 * with its icon and name, at a desk beside it and on a phone in a sheet
 * (ComposerPanel). A tool closes it once it did its work (useToolDone),
 * and the text takes the focus back, so the keyboard returns where iOS
 * lets a page bring it.
 */
export function ComposerAdd({
  editor,
  marked,
  children,
}: {
  editor: Editor | undefined;
  /** Something chosen there is set (a priority): a dot on the "+", in
   * that choice's colour (a class `is-<marked>`). */
  marked: string | undefined;
  /** The tools, each a `ToolButton`. */
  children: ReactNode;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const done = useCallback(
    (focusField = true) => {
      setOpen(false);
      if (focusField) focusFieldAfter(editor);
    },
    [editor],
  );
  return (
    <ComposerPanel
      label={t('chat.composer.more')}
      icon={<Plus aria-hidden />}
      className={marked ? `composer-more is-marked is-${marked}` : 'composer-more'}
      open={open}
      onOpenChange={setOpen}
      atStart
    >
      <ToolSheet value={done}>
        <div className="composer-tools">{children}</div>
      </ToolSheet>
    </ComposerPanel>
  );
}
