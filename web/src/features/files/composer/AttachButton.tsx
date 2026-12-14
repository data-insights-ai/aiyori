// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Paperclip } from 'lucide-react';
import { useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';

import { ToolButton, useToolDone } from '../../../ui/composerTools';

/** Opens the file chooser: the alternative to dropping files (WCAG
 * 2.5.7). The input stays hidden, from assistive technology too: the
 * button is the way in. The composer's "+" closes once
 * files are chosen or the chooser is cancelled. */
export function AttachButton({ onFiles }: { onFiles: (files: FileList) => void }) {
  const { t } = useTranslation();
  const input = useRef<HTMLInputElement>(null);
  const done = useToolDone();
  useEffect(() => {
    const node = input.current;
    const cancelled = () => {
      done();
    };
    node?.addEventListener('cancel', cancelled);
    return () => node?.removeEventListener('cancel', cancelled);
  }, [done]);
  return (
    <>
      <ToolButton
        label={t('attachments.attach')}
        icon={<Paperclip aria-hidden />}
        onClick={() => {
          input.current?.click();
        }}
      />
      <input
        ref={input}
        type="file"
        multiple
        hidden
        onChange={(event) => {
          if (event.target.files) onFiles(event.target.files);
          event.target.value = '';
          done();
        }}
      />
    </>
  );
}
