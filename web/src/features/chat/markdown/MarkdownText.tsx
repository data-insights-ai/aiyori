// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { CodeBlock, TextLink } from '@data-insights-ai/ui';
import { type ComponentProps, lazy, type ReactNode, Suspense, useId } from 'react';
import { useTranslation } from 'react-i18next';
import ReactMarkdown, { type Components, type ExtraProps } from 'react-markdown';
import remarkGfm from 'remark-gfm';

import { EmojiToken, emojiAttribute, remarkEmoji } from './emojiMarkdown';
import { remarkHtmlText } from './htmlText';
import { remarkLineBreaks, withEmptyLines } from './lines';
import { LinkBlock, type LinkBlocks, remarkLinkBlocks, ShownLinkBlocks } from './linkBlocks';
import {
  MentionChip,
  mentionAttribute,
  NamedPerson,
  namedAttribute,
  remarkMentions,
} from './mentionMarkdown';
import { slot } from '../../slots';
import { PartBoundary } from '../../../ui/PartBoundary';
import '../chat.css';

// A message's Markdown, rendered without raw HTML: HTML in the text shows as
// text (htmlText.ts; there is no rehype-raw), and the URL filter leaves out
// javascript: and other unsafe links. Images are shown as links, so a
// message cannot load a tracking pixel; only an image a feature passes on
// through the api (slot markdownImages: a GIF from the provider) shows as
// one. A custom emoji `:name:` shows as
// its image. Headings read as bold lines, as chat apps show them. A line
// break is a new line; the first blank line breaks two blocks, each
// further one is an empty line, up to two (lines.ts). A mention token <@user-id> shows as a name chip.
// Overrides keep the attributes the renderer sets
// (ids, aria-describedby, data-footnote-*), which footnotes link through.

// The renderer's syntax node is no DOM attribute.
function withoutNode<T extends ExtraProps>(props: T): Omit<T, 'node'> {
  const rest = { ...props };
  delete rest.node;
  return rest;
}

// A heading in a message is a bold paragraph, not one of the page's
// headings; like a paragraph (components.p) it may hold a mention's card.
function heading(props: ComponentProps<'h2'> & ExtraProps) {
  const { className, children, ...rest } = withoutNode(props);
  return (
    <div
      {...rest}
      role="paragraph"
      className={className ? `md-heading ${className}` : 'md-heading'}
    >
      {children}
    </div>
  );
}

function Link(props: ComponentProps<'a'> & ExtraProps) {
  const { href, children, ...rest } = withoutNode(props);
  if (!href) return <>{children}</>;
  // A footnote's link stays in the message; everything else opens apart.
  if (href.startsWith('#'))
    return (
      <TextLink href={href} {...rest}>
        {children}
      </TextLink>
    );
  return (
    <TextLink href={href} {...rest} target="_blank" rel="noopener noreferrer nofollow">
      {children}
    </TextLink>
  );
}

function Code({ className, children }: { className: string | undefined; children?: ReactNode }) {
  const { t } = useTranslation();
  const text = typeof children === 'string' ? children : '';
  const code = text.replace(/\n$/, '');
  // A fenced block carries its language as a class, or ends in a newline.
  if (className !== undefined) {
    const label = t('chat.message.codeIn', { language: language(className) });
    // Plain until the highlighter has loaded, then coloured.
    return (
      <Suspense fallback={<CodeBlock label={label}>{code}</CodeBlock>}>
        <HighlightedCode language={language(className)} label={label} text={code} />
      </Suspense>
    );
  }
  if (text.includes('\n')) return <CodeBlock label={t('chat.message.code')}>{code}</CodeBlock>;
  return <code className="md-code">{children}</code>;
}

const HighlightedCode = lazy(() =>
  import('./HighlightedCode').then((m) => ({ default: m.HighlightedCode })),
);

function language(className: string): string {
  return className.replace(/^language-/, '');
}

const components: Components = {
  a: Link,
  // A paragraph may hold a mention, whose profile card is a block (the
  // design system's Flyout), which a <p> cannot contain; its margin is 0
  // (styles.css), so a div with the paragraph role reads and looks the same.
  // An empty line (lines.ts) adds one line to the gap before it.
  p: ({ children }) => (
    <div role="paragraph" className={children === '\u00a0' ? 'md-empty' : undefined}>
      {children}
    </div>
  ),
  // CodeBlock draws its own frame; the <pre> around it would add a second.
  pre: ({ children }) => <>{children}</>,
  code: ({ className, children }) => <Code className={className}>{children}</Code>,
  span: (props) => {
    const userId: unknown = (props as Record<string, unknown>)[mentionAttribute];
    if (typeof userId === 'string') return <MentionChip userId={userId} />;
    const named: unknown = (props as Record<string, unknown>)[namedAttribute];
    if (typeof named === 'string') return <NamedPerson userId={named} />;
    const emoji: unknown = (props as Record<string, unknown>)[emojiAttribute];
    if (typeof emoji === 'string') return <EmojiToken name={emoji} />;
    return <span {...withoutNode(props)} />;
  },
  img: ({ src, alt }) => {
    const href = typeof src === 'string' ? src : undefined;
    const plugged =
      href === undefined ? undefined : slot('markdownImages').find((p) => p.accepts(href));
    if (plugged && href !== undefined)
      return (
        <PartBoundary>
          <plugged.Image src={href} alt={alt ?? ''} />
        </PartBoundary>
      );
    return <Link href={href}>{alt || src}</Link>;
  },
  div: (props) => <LinkBlock {...withoutNode(props)} />,
  h1: heading,
  h2: heading,
  h3: heading,
  h4: heading,
  h5: heading,
  h6: heading,
};

/** A hast node, as far as the footnote label needs it. */
interface Node {
  properties?: Record<string, unknown>;
  children?: Node[];
}

/** The footnote label's id is fixed ("footnote-label") whatever the
 * clobber prefix, so it would repeat on a page of messages; this prefixes
 * it and the references that point to it. */
function prefixFootnoteLabel(prefix: string) {
  const label = 'footnote-label';
  const walk = (node: Node) => {
    const p = node.properties;
    if (p?.id === label) p.id = prefix + label;
    if (Array.isArray(p?.ariaDescribedBy))
      p.ariaDescribedBy = p.ariaDescribedBy.map((v: unknown) => (v === label ? prefix + label : v));
    node.children?.forEach(walk);
  };
  return () => walk;
}

/** How a message's Markdown is read, the same for the text as it shows
 * and for the list of where it leads (MarkdownTargets), so the list holds
 * every link the text renders: one parse, one tree. */
const remarkPlugins = [remarkGfm, remarkMentions, remarkEmoji, remarkHtmlText, remarkLineBreaks];

/** Renders a message's Markdown: GFM with autolinks, strike, tables and
 * footnotes. Footnote ids carry the message's `id` and this rendering's own
 * one, so they stay unique on a page of many messages, and when one message
 * shows twice (a thread's first message, a reply also in the channel). */
export function MarkdownText({
  id,
  text,
  linkBlocks,
}: {
  id: string;
  text: string;
  linkBlocks?: LinkBlocks | undefined;
}) {
  const { t } = useTranslation();
  const prefix = `m-${id}-${useId().replace(/[^A-Za-z0-9_-]/g, '')}-`;
  return (
    <div className="md">
      <ShownLinkBlocks value={linkBlocks}>
        <ReactMarkdown
          remarkPlugins={[...remarkPlugins, remarkLinkBlocks(linkBlocks)]}
          rehypePlugins={[prefixFootnoteLabel(prefix)]}
          remarkRehypeOptions={{
            clobberPrefix: prefix,
            footnoteLabel: t('chat.message.footnotes'),
            footnoteBackLabel: (index) => t('chat.message.footnoteBack', { number: index + 1 }),
          }}
          components={components}
        >
          {withEmptyLines(text)}
        </ReactMarkdown>
      </ShownLinkBlocks>
    </div>
  );
}

/** A hast node, as far as the list of a text's targets needs it. */
interface Hast {
  type: string;
  tagName?: string;
  value?: string;
  properties?: Record<string, unknown>;
  children?: Hast[];
}

/** A rehype plugin: the tree becomes a list of where the text leads and
 * whom it reaches, each once, in order: every link's and image's address
 * as plain text (also one the renderer would drop), and every mention as
 * the plain name of whom it notifies, under a caption that names the
 * list. Nothing else of the text stays. */
function onlyTargets(label: string, captionId: string) {
  const item = (child: Hast): Hast => ({
    type: 'element',
    tagName: 'li',
    properties: {},
    children: [child],
  });
  return () => (tree: Hast) => {
    const items: Hast[] = [];
    const seen = new Set<string>();
    const add = (key: string, child: Hast) => {
      if (seen.has(key)) return;
      seen.add(key);
      items.push(item(child));
    };
    const walk = (node: Hast) => {
      const p = node.properties ?? {};
      const href = node.tagName === 'a' ? p.href : node.tagName === 'img' ? p.src : undefined;
      if (typeof href === 'string' && !href.startsWith('#'))
        add(`link ${href}`, { type: 'text', value: href });
      const mention = p[mentionAttribute] ?? p[namedAttribute];
      if (typeof mention === 'string')
        add(`mention ${mention}`, {
          type: 'element',
          tagName: 'span',
          properties: { [namedAttribute]: mention },
          children: [],
        });
      node.children?.forEach(walk);
    };
    walk(tree);
    tree.children =
      items.length === 0
        ? []
        : [
            {
              type: 'element',
              tagName: 'div',
              properties: { id: captionId, className: ['md-targets-caption'] },
              children: [{ type: 'text', value: label }],
            },
            {
              type: 'element',
              tagName: 'ul',
              properties: { className: ['md-targets'], ariaLabelledBy: captionId },
              children: items,
            },
          ];
  };
}

/** Where a message's Markdown leads and whom it reaches, as a plain list
 * under the visible caption `label`: each link's real address but those of
 * `linkBlocks`, whatever its text says, and each person or group it mentions. Nothing when it
 * has neither. */
export function MarkdownTargets({
  text,
  label,
  linkBlocks,
}: {
  text: string;
  label: string;
  linkBlocks?: LinkBlocks | undefined;
}) {
  // Not clobbered by the renderer: the list names itself by it.
  const captionId = `targets-${useId().replace(/[^A-Za-z0-9_-]/g, '')}`;
  return (
    <ReactMarkdown
      remarkPlugins={[...remarkPlugins, remarkLinkBlocks(linkBlocks)]}
      rehypePlugins={[onlyTargets(label, captionId)]}
      components={components}
    >
      {withEmptyLines(text)}
    </ReactMarkdown>
  );
}
