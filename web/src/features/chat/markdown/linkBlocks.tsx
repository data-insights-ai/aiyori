// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type ComponentProps, createContext, type ReactNode, use } from 'react';

/** Paragraphs that hold a link alone and show as a block of a feature's
 * own, such as a document's live blocks. */
export interface LinkBlocks {
  /** What the block at this address shows as; undefined leaves the link. */
  show: (address: string) => ReactNode | undefined;
}

export const ShownLinkBlocks = createContext<LinkBlocks | undefined>(undefined);

const linkBlockAttribute = 'data-link-block';

interface Mdast {
  type: string;
  url?: string;
  data?: Record<string, unknown>;
  children?: Mdast[];
}

/** A remark plugin: finds them in the parsed text, so never in code. */
export function remarkLinkBlocks(blocks: LinkBlocks | undefined) {
  const walk = (node: Mdast) => {
    const link = node.type === 'paragraph' ? node.children?.[0] : undefined;
    if (link?.type === 'link' && link.url !== undefined && node.children?.length === 1) {
      if (blocks?.show(link.url) === undefined) return;
      node.data = { hName: 'div', hProperties: { [linkBlockAttribute]: link.url } };
      node.children = [];
      return;
    }
    node.children?.forEach(walk);
  };
  return () => (tree: Mdast) => {
    if (blocks) walk(tree);
  };
}

/** A div of the rendered text, which is one of these blocks or as it is. */
export function LinkBlock(props: ComponentProps<'div'>) {
  const blocks = use(ShownLinkBlocks);
  const address: unknown = (props as Record<string, unknown>)[linkBlockAttribute];
  if (typeof address === 'string') return <>{blocks?.show(address)}</>;
  return <div {...props} />;
}
