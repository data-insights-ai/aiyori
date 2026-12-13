// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type CSSProperties, type Ref, useState } from 'react';

import './gifs.css';

/** The height GIPHY's rendition has, which a posted GIF shows at most. */
const shownHeight = 200;

/**
 * A GIF's image in a box of its shape, so nothing moves when it arrives:
 * a plain tinted box until it has loaded, and its title in that box when
 * it cannot be loaded, never the browser's broken image. A GIF without a
 * size (one the provider gave none) takes a square. `src` changes between
 * the still and the moving image; once one loaded, the box stays shown.
 */
export function GifFrame({
  src,
  alt,
  title,
  width,
  height,
  imgRef,
  posted = false,
}: {
  src: string;
  /** The image's alternative text: its title in a message, empty where a
   * button around it is named. */
  alt: string;
  title: string;
  width: number | undefined;
  height: number | undefined;
  imgRef?: Ref<HTMLImageElement>;
  /** In a message: at most as high as the provider's rendition. */
  posted?: boolean;
}) {
  const [loaded, setLoaded] = useState(false);
  const [failed, setFailed] = useState(false);
  const w = width !== undefined && width > 0 ? width : shownHeight;
  const h = height !== undefined && height > 0 ? height : shownHeight;
  const style = {
    '--gif-ratio': `${String(w)} / ${String(h)}`,
    ...(posted && { '--gif-width': `${String(Math.round((shownHeight * w) / h))}px` }),
  } as CSSProperties;
  const state = failed ? 'failed' : loaded ? 'loaded' : 'loading';
  return (
    <span className="gif-frame" data-state={state} style={style}>
      {failed ? (
        <span className="gif-fallback">{title}</span>
      ) : (
        <img
          ref={imgRef}
          src={src}
          alt={alt}
          width={w}
          height={h}
          loading="lazy"
          decoding="async"
          onLoad={() => {
            setLoaded(true);
          }}
          onError={() => {
            setFailed(true);
          }}
        />
      )}
    </span>
  );
}
