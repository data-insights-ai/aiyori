// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import { X } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { GifFrame } from './GifFrame';
import { type Gif, gifImageUrl } from './queries';
import './gifs.css';

/** The GIF chosen for the next message, above the text: its first frame
 * (nothing moves on its own) in a box of its shape, and a button that
 * takes it out. */
export function ChosenGif({ gif, onRemove }: { gif: Gif; onRemove: () => void }) {
  const { t } = useTranslation();
  const remove = t('gifs.remove', { title: gif.title });
  return (
    <figure className="gif-chosen" aria-label={t('gifs.chosen')}>
      <GifFrame
        key={gif.id}
        src={gifImageUrl(gif.id, true)}
        alt={gif.title}
        title={gif.title}
        width={gif.width}
        height={gif.height}
      />
      <Button
        type="button"
        variant="ghost"
        size="sm"
        iconOnly
        aria-label={remove}
        title={remove}
        onClick={onRemove}
      >
        <X aria-hidden />
      </Button>
    </figure>
  );
}
