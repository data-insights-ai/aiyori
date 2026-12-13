// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

/** The link a posted GIF has (searchGifs' markdown): the api's own, so
 * readers load it from Aiyori and never from the provider, with its size
 * as the fragment when the provider gave one. */
const gifLink = /^\/api\/v1\/gifs\/([A-Za-z0-9]{1,64})\/image(?:#(\d{1,4})x(\d{1,4}))?$/;

/** A GIF a message names: its id, and its size when the link gives one. */
export interface PostedGif {
  id: string;
  width: number | undefined;
  height: number | undefined;
}

/** The GIF a message's image names, if it names one. */
export function gifOf(src: string | undefined): PostedGif | undefined {
  const m = src === undefined ? null : gifLink.exec(src);
  if (!m?.[1]) return undefined;
  const size = (s: string | undefined) => (s === undefined ? undefined : Number(s));
  return { id: m[1], width: size(m[2]), height: size(m[3]) };
}

/** Whether a message's image is a posted GIF, which Markdown shows as one
 * (slot markdownImages). */
export const isPostedGif = (src: string) => gifOf(src) !== undefined;
