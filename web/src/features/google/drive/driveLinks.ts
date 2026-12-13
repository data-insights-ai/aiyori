// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

/** The most Drive files a message shows cards of. */
const maxCards = 3;

// The links Google gives a file: docs.google.com/<kind>/d/<id>/…,
// drive.google.com/file/d/<id>/… and drive.google.com/open?id=<id>.
const fileLink =
  /https:\/\/(?:docs|drive)\.google\.com\/(?:[a-z]+\/)?(?:u\/\d+\/)?(?:d|file\/d)\/([A-Za-z0-9_-]{1,200})|https:\/\/drive\.google\.com\/open\?id=([A-Za-z0-9_-]{1,200})/g;

/** The ids of the Google Drive files a text links to, the first three
 * distinct ones. */
export function driveFileIds(markdown: string): string[] {
  const ids: string[] = [];
  for (const m of markdown.matchAll(fileLink)) {
    const id = m[1] ?? m[2];
    if (id !== undefined && !ids.includes(id)) ids.push(id);
    if (ids.length === maxCards) break;
  }
  return ids;
}

/** A file's link as text for the message field. */
export function driveLinkMarkdown(name: string, link: string): string {
  return `[${name.replace(/[[\]\\]/g, '\\$&')}](${link})`;
}
