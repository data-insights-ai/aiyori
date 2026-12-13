// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { escapeText } from '../../chat/markdown';
import type { MyMail } from './myMailQueries';

/** The most characters of a mail's text offered to quote. */
export const quotable = 2000;

/** Who sent a mail, as a reader reads it. */
export function senderOf(mail: MyMail): string {
  return mail.from.name ? `${mail.from.name} <${mail.from.email}>` : mail.from.email;
}

/** A line of a mail as plain text in a message: what would format inline
 * escaped (escapeText), a mention token (`<@…>`, which the mail's sender
 * wrote, not the person) written so it mentions nobody, as chat writes a
 * quoted message's, and what would make it a heading, a list, a table, a
 * rule, a quote or code at its start escaped. */
export function plainLine(line: string): string {
  const text = escapeText(line.trimStart()).replaceAll('<@', '\\<@');
  return text
    .replace(/^(\d+)([.)])/, '$1\\$2')
    .replace(/^(#|>|\[|\||[-+*](?=\s|$)|=+$|-+$)/, (m) => `\\${m}`);
}

/** A mail shared into a conversation as message text: its subject, sender
 * and date as a card over the part the person chose to quote, each line
 * as written. No link: it would open the sharer's own mailbox. */
export function mailQuoteMarkdown(
  mail: MyMail,
  quote: string,
  sentAt: string,
  noSubject: string,
): string {
  const lines = [
    `**${plainLine(mail.subject || noSubject)}**`,
    plainLine(`${senderOf(mail)} · ${sentAt}`),
  ];
  const body = quote.trim();
  if (body !== '') lines.push('', ...body.split('\n').map((l) => plainLine(l)));
  return lines.map((l) => (l === '' ? '>' : `> ${l}`)).join('\n');
}
