// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type MdNode, splitText } from './textTokens';
import {
  CustomEmojiImage,
  emoticonEmoji,
  emoticonPattern,
  useEmojiByName,
  useShortCodes,
} from '../emojipicker';

/** The element an emoji token becomes, for Markdown's `span` override. */
export const emojiAttribute = 'data-emoji';

const token = /:([a-z0-9_+-]{1,40}):/g;

/** An emoticon as its emoji, a text node of its own. */
function emoticons(text: string): MdNode[] {
  return splitText(text, emoticonPattern, (match) => {
    const emoji = emoticonEmoji(match.groups?.face ?? '');
    return emoji === undefined ? undefined : { type: 'text', value: emoji };
  });
}

function tokens(node: MdNode): MdNode[] {
  if (node.type !== 'text' || !node.value?.includes(':')) return [node];
  return splitText(node.value, token, (match) => ({
    type: 'emojiToken',
    data: { hName: 'span', hProperties: { [emojiAttribute]: match[1] ?? '' } },
    children: [],
  }));
}

function walk(node: MdNode) {
  if (!node.children) return;
  node.children = node.children.flatMap((child) => {
    if (child.type === 'text' && child.value !== undefined)
      return emoticons(child.value).flatMap(tokens);
    walk(child);
    return [child];
  });
}

/** A remark plugin: each `:name:` in text becomes an emoji element, and a
 * text emoticon (`:)`, `<3`) its emoji, as Mattermost shows them. Code
 * keeps both as written, since code is no text node. */
export function remarkEmoji() {
  return (tree: MdNode) => {
    walk(tree);
  };
}

/** An emoji token: the workspace's custom emoji of that name as its image,
 * else the standard emoji of that short code (`:+1:`, `:tada:`), named by
 * the code; else, deleted or never added, the token as written. */
export function EmojiToken({ name }: { name: string }) {
  const custom = useEmojiByName().get(name);
  const standard = useShortCodes()?.byName.get(name);
  if (custom) return <CustomEmojiImage emoji={custom} />;
  if (standard !== undefined)
    return (
      <span role="img" aria-label={`:${name}:`} title={`:${name}:`}>
        {standard}
      </span>
    );
  return <span {...{ [emojiAttribute]: name }}>{`:${name}:`}</span>;
}
