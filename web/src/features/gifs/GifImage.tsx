// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import './gifs.css';
import { useReducedMotion } from '../../ui/motion';
import { GifFrame } from './GifFrame';
import { gifOf, type PostedGif } from './gifLink';
import { gifImageUrl, useGifSettings } from './queries';

/**
 * A posted GIF, its title as alternative text, in a box of its size from
 * the first frame (GifFrame). It shows its first frame and plays only on
 * its toggle, named with its title; for readers who ask for reduced
 * motion it never plays and has no toggle. While GIF search is off the
 * image is not loaded and its title shows as text, as the server would
 * not pass it on. A message's image plugs in here (slot markdownImages)
 * when its link is a posted GIF's.
 */
export function GifImage({ src, alt }: { src: string; alt: string }) {
  const gif = gifOf(src);
  return gif ? <Posted gif={gif} alt={alt} /> : null;
}

function Posted({ gif, alt }: { gif: PostedGif; alt: string }) {
  const { t } = useTranslation();
  const on = useGifSettings().data?.enabled === true;
  const reduced = useReducedMotion();
  const [playing, setPlaying] = useState(false);
  const title = alt.trim() === '' ? t('gifs.untitled') : alt;
  if (!on) return <span className="gif-off">{title}</span>;
  const moving = playing && !reduced;
  return (
    <span className="gif">
      <GifFrame
        src={gifImageUrl(gif.id, !moving)}
        alt={title}
        title={title}
        width={gif.width}
        height={gif.height}
        posted
      />
      {!reduced && (
        <Button
          variant="secondary"
          size="sm"
          type="button"
          aria-label={t(moving ? 'gifs.pauseLabel' : 'gifs.playLabel', { title })}
          onClick={() => {
            setPlaying(!moving);
          }}
        >
          {t(moving ? 'gifs.pause' : 'gifs.play')}
        </Button>
      )}
    </span>
  );
}
