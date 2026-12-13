// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { CodeBlock } from '@data-insights-ai/ui';
import { common, createLowlight } from 'lowlight';
import type { ReactNode } from 'react';

import './highlight.css';

// highlight.js's common languages through lowlight, which returns a tree
// rather than HTML, so nothing is set as markup. Loaded with the first
// fenced block that names a language (Markdown.tsx).
const lowlight = createLowlight(common);

/** A node of lowlight's tree, as far as rendering needs it. */
interface Node {
  type: string;
  value?: string;
  properties?: { className?: unknown };
  children?: Node[];
}

function render(nodes: Node[]): ReactNode[] {
  return nodes.map((node, i) => {
    if (node.type === 'text') return node.value ?? '';
    const names = node.properties?.className;
    const className = Array.isArray(names) ? names.join(' ') : undefined;
    return (
      // The tree is fixed for a text: its order is the key.
      <span key={i} className={className}>
        {render(node.children ?? [])}
      </span>
    );
  });
}

/**
 * A fenced code block in a language highlight.js knows, coloured by its
 * syntax in the design system's code frame (a named region with a tab
 * stop, lines kept as written and scrolled sideways, as CodeBlock's log
 * variant); any other language is a plain CodeBlock.
 */
export function HighlightedCode({
  language,
  label,
  text,
}: {
  language: string;
  label: string;
  text: string;
}) {
  if (!lowlight.registered(language)) return <CodeBlock label={label}>{text}</CodeBlock>;
  const tree = lowlight.highlight(language, text) as { children: Node[] };
  return (
    <div className="di-codeblock is-log md-highlight">
      <pre className="di-codeblock-scroll" tabIndex={0} role="region" aria-label={label}>
        <code className="di-codeblock-code">{render(tree.children)}</code>
      </pre>
    </div>
  );
}
