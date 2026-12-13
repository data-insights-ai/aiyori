// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Dialog, DialogFooter } from '@data-insights-ai/ui';
import { ChevronLeft, ChevronRight, Download, ZoomIn, ZoomOut } from 'lucide-react';
import { type ReactNode, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  TransformComponent,
  TransformWrapper,
  useControls,
  useTransformComponent,
} from 'react-zoom-pan-pinch';
// The viewer's own rules as a file: the CSP refuses the <style> it would
// inject (disableStyleInjection below).
import 'react-zoom-pan-pinch/dist/styles.css';
import './files.css';

/** How far it zooms, as a multiple of the view fitted to the window. */
const maxScale = 4;

/** One image the viewer shows. */
export interface LightboxImage {
  src: string;
  name: string;
}

/** A message's images at full size (ZoomDialog), so a large image is read
 * without downloading it. It opens at `start`. */
export function Lightbox({
  open,
  images,
  start,
  onClose,
}: {
  open: boolean;
  images: LightboxImage[];
  start: number;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const [index, setIndex] = useState(start);
  const count = images.length;
  const image = images[index] ?? images[0];
  if (!image) return null;
  return (
    <ZoomDialog
      open={open}
      title={image.name}
      onClose={() => {
        setIndex(start);
        onClose();
      }}
      viewKey={image.src}
      paging={{
        index,
        count,
        go: setIndex,
        previous: t('attachments.previous'),
        next: t('attachments.next'),
        place: t('attachments.place', { n: index + 1, count }),
      }}
      download={
        <Button variant="secondary" href={image.src} download={image.name}>
          <Download aria-hidden />
          {t('attachments.download')}
        </Button>
      }
    >
      <img className="att-lightbox-image" src={image.src} alt={image.name} />
    </ZoomDialog>
  );
}

/** Where the viewer is among the views it pages through, and their labels. */
export interface Paging {
  index: number;
  count: number;
  go: (index: number) => void;
  previous: string;
  next: string;
  place: string;
}

/** One view at a time at full size, an image or a PDF's page, in the
 * design system's dialog, which moves focus in, closes on Escape or the
 * close button and returns focus to what opened it. The arrow keys, Page
 * Up, Page Down and the buttons page through the views. Each opens fitted
 * to the window and zooms in place: around the pointer for the wheel or a
 * double-click, around the fingers for a pinch on a trackpad or a touch
 * screen, around the middle for the buttons; zoomed in, it is dragged. A
 * `status` (loading, an error) shows in place of the view, without zoom. */
export function ZoomDialog({
  open,
  title,
  onClose,
  viewKey,
  paging,
  status,
  download,
  children,
}: {
  open: boolean;
  title: string;
  onClose: () => void;
  /** A new key opens fitted again. */
  viewKey: string;
  paging: Paging;
  status?: ReactNode;
  download: ReactNode;
  children: ReactNode;
}) {
  const { t } = useTranslation();
  const { index, count, go } = paging;
  // The keys page wherever the focus is in the dialog.
  useEffect(() => {
    if (!open || count < 2) return;
    const page = (event: KeyboardEvent) => {
      const by = pageKeys[event.key] ?? 0;
      if (by === 0) return;
      event.preventDefault();
      go(Math.min(count - 1, Math.max(0, index + by)));
    };
    window.addEventListener('keydown', page);
    return () => {
      window.removeEventListener('keydown', page);
    };
  }, [open, count, index, go]);
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={title}
      closeLabel={t('attachments.close')}
      placement="center"
      size="xl"
    >
      {open && (
        <TransformWrapper
          key={viewKey}
          minScale={1}
          maxScale={maxScale}
          centerOnInit
          doubleClick={{ mode: 'toggle', step: 1 }}
          wheel={{ step: 0.2 }}
        >
          {status ?? (
            <TransformComponent
              disableStyleInjection
              wrapperClass="att-lightbox-frame"
              contentClass="att-lightbox-content"
            >
              {children}
            </TransformComponent>
          )}
          <DialogFooter>
            {/* One row, also where a phone stacks the footer's actions. */}
            <span className="att-lightbox-tools">
              {count > 1 && <PagingButtons paging={paging} />}
              {status === undefined && <ZoomButtons />}
            </span>
            {download}
          </DialogFooter>
        </TransformWrapper>
      )}
    </Dialog>
  );
}

const pageKeys: Partial<Record<string, number>> = {
  ArrowLeft: -1,
  ArrowRight: 1,
  PageUp: -1,
  PageDown: 1,
};

/** The previous and the next view, with where this one is among them. */
function PagingButtons({ paging }: { paging: Paging }) {
  const { index, count, go } = paging;
  return (
    <>
      <Button
        variant="ghost"
        aria-label={paging.previous}
        disabled={index === 0}
        onClick={() => {
          go(index - 1);
        }}
      >
        <ChevronLeft aria-hidden />
      </Button>
      <span className="att-lightbox-place" aria-live="polite">
        {paging.place}
      </span>
      <Button
        variant="ghost"
        aria-label={paging.next}
        disabled={index === count - 1}
        onClick={() => {
          go(index + 1);
        }}
      >
        <ChevronRight aria-hidden />
      </Button>
    </>
  );
}

/** Zoom out and in around the middle of the view, each off at its end. */
function ZoomButtons() {
  const { t } = useTranslation();
  const { zoomIn, zoomOut } = useControls();
  const scale = useTransformComponent(({ state }) => state.scale);
  return (
    <>
      <Button
        variant="ghost"
        aria-label={t('attachments.zoomOut')}
        disabled={scale <= 1}
        onClick={() => {
          void zoomOut(0.5);
        }}
      >
        <ZoomOut aria-hidden />
      </Button>
      <Button
        variant="ghost"
        aria-label={t('attachments.zoomIn')}
        disabled={scale >= maxScale}
        onClick={() => {
          void zoomIn(0.5);
        }}
      >
        <ZoomIn aria-hidden />
      </Button>
    </>
  );
}
