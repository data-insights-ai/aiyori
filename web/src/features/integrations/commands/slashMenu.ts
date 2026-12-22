// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import type { SlashSuggestion } from '../../slots';
import { type Command, useCommands } from './commandQueries';

/** What a sent text runs: a command the channel knows, with its arguments. */
export interface CommandCall {
  name: string;
  arguments: string;
}

const typingName = /^\/[a-z0-9-]*$/;
const call = /^\/([a-z0-9-]+)(?:\s+([\s\S]*))?$/;

/**
 * The composer's `/` menu: while the text is a slash and a name without a
 * space, the channel's commands whose name starts with it; taking one
 * completes it to `/name `. `match` says which command a sent text runs;
 * an unknown or withheld `/word` runs none, and the composer asks before
 * it posts one. `ready` says the
 * commands are known (or failed to load).
 */
export function useSlashMenu(channelId: string, withheld: (name: string) => boolean) {
  const { t } = useTranslation();
  const query = useCommands(channelId);
  // Read when a key is typed or a text sent: an action withholds a command
  // for a while (`/gif` while Send sends an email).
  const commands = () => (query.data ?? []).filter((c) => !withheld(c.name));
  // Built-in and agent commands are Aiyori's, so their texts are
  // translated by name; an integration's are its admin's, a workflow's
  // its name.
  const describe = (c: Command) =>
    c.source === 'integration' || c.source === 'workflow'
      ? c.description
      : t(`integrations.${c.source}.${c.name}`, { defaultValue: c.description });

  const suggest = (text: string): SlashSuggestion | undefined => {
    if (!typingName.test(text)) return undefined;
    const prefix = text.slice(1);
    const items = commands()
      .filter((c) => c.name.startsWith(prefix))
      .map((c) => ({
        value: c.name,
        label: c.argumentHint === '' ? `/${c.name}` : `/${c.name} ${c.argumentHint}`,
        meta: describe(c),
      }));
    return {
      items,
      apply: (name) => ({ text: `/${name} `, caret: name.length + 2 }),
    };
  };

  const match = (text: string): CommandCall | undefined => {
    const found = call.exec(text.trim());
    const name = found?.[1];
    if (name === undefined || !commands().some((c) => c.name === name)) return undefined;
    return { name, arguments: (found?.[2] ?? '').trim() };
  };

  // The list is read at each keystroke, so a `/` typed before it loads would
  // find none. A guest asks for none (docs/explanation/guests.md): its query never runs, and
  // the composer is ready with no commands.
  return { suggest, match, ready: !query.isLoading };
}
