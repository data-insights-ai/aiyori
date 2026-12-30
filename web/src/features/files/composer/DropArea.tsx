// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useEffect, useEffectEvent, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';

const carriesFiles = (event: DragEvent) => event.dataTransfer?.types.includes('Files') === true;

/** Takes files dropped anywhere in the composer's conversation or thread
 * (its section), and shows it while they are over it; and files pasted
 * into the composer. The attach button is the way without dragging
 * (WCAG 2.5.7). */
export function DropArea({ onFiles }: { onFiles: (files: FileList) => void }) {
  const { t } = useTranslation();
  const here = useRef<HTMLSpanElement>(null);
  const [over, setOver] = useState<Element>();
  const take = useEffectEvent(onFiles);
  useEffect(() => {
    const area = here.current?.closest('section');
    if (!area) return;
    const listening = new AbortController();
    const { signal } = listening;
    // A picture dragged from this page carries a file too: only what comes
    // from outside is attached. No dragend follows when the dragged element
    // is gone by then; the pointer moves again only after the drag.
    let own = false;
    const ended = () => {
      own = false;
    };
    document.addEventListener('dragstart', () => (own = true), { signal, capture: true });
    document.addEventListener('dragend', ended, { signal, capture: true });
    document.addEventListener('pointermove', ended, { signal, capture: true });
    // Before the editor reads it. Formatted text may bring a picture of
    // itself (a spreadsheet's cells): that is pasted as text. A file may
    // bring its name as plain text.
    here.current?.closest('form')?.addEventListener(
      'paste',
      (event) => {
        const pasted = event.clipboardData;
        if (!pasted?.files.length) return;
        if (pasted.types.includes('text/plain') && pasted.types.includes('text/html')) return;
        event.preventDefault();
        event.stopPropagation();
        take(pasted.files);
      },
      { signal, capture: true },
    );
    area.addEventListener(
      'dragover',
      (event) => {
        if (own || !carriesFiles(event)) return;
        event.preventDefault();
        setOver(area);
      },
      { signal },
    );
    area.addEventListener(
      'dragleave',
      (event) => {
        if (!area.contains(event.relatedTarget as Node | null)) setOver(undefined);
      },
      { signal },
    );
    area.addEventListener(
      'drop',
      (event) => {
        if (own || !carriesFiles(event) || !event.dataTransfer) return;
        event.preventDefault();
        setOver(undefined);
        take(event.dataTransfer.files);
      },
      { signal },
    );
    return () => {
      listening.abort();
    };
  }, []);
  return (
    <>
      <span ref={here} hidden />
      {over &&
        createPortal(
          <div className="files-drop" aria-hidden>
            <p>{t('attachments.hint')}</p>
          </div>,
          over,
        )}
    </>
  );
}
