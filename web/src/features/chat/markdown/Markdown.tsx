// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type ComponentProps, Suspense } from 'react';

import { loadable } from '../../../ui/loadable';
import './highlight.css';

type Text = typeof import('./MarkdownText').MarkdownText;
type Targets = typeof import('./MarkdownText').MarkdownTargets;

// The renderer (react-markdown, remark-gfm and the message's own plugins)
// is a chunk of its own, so the first load holds the shell and the sign-in
// check only; the first message that shows loads it.
const renderer = loadable<ComponentProps<Text>>(() =>
  import('./MarkdownText').then((m) => m.MarkdownText),
);

const targets = loadable<ComponentProps<Targets>>(() =>
  import('./MarkdownText').then((m) => m.MarkdownTargets),
);

/** Loads the Markdown renderer ahead of the first message: the text and
 * the list of where it leads come from the same chunk. */
export async function loadMarkdown() {
  await Promise.all([renderer.load(), targets.load()]);
}

/** Renders a message's Markdown (MarkdownText); until the renderer is
 * there, the text shows as written, line by line, so nothing jumps
 * empty and a screen reader reads it already. */
export function Markdown(props: ComponentProps<Text>) {
  return (
    <Suspense fallback={<div className="md md-plain">{props.text}</div>}>
      <renderer.Lazy {...props} />
    </Suspense>
  );
}

/** Where a message's Markdown leads and whom it reaches (MarkdownTargets),
 * for a text the reader sends without seeing its source; nothing until
 * the renderer is there. */
export function MarkdownTargets(props: ComponentProps<Targets>) {
  return (
    <Suspense fallback={null}>
      <targets.Lazy {...props} />
    </Suspense>
  );
}
