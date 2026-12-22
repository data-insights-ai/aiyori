// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

/** The most mails of an answer a reply is offered for. */
const maxMails = 5;

// The link Aiyori gives one of the person's mails:
// mail.google.com/mail/?authuser=<address>#all/<id> (searchMyMail).
const mailLink = /https:\/\/mail\.google\.com\/mail\/[^\s)#]*#all\/([A-Za-z0-9]{1,64})/g;

// A Markdown link, as an answer names a source it read.
const link = /^\[(?:\\.|[^\]\\])*\]\([^)\s]+\)$/;

/** Whether a paragraph names sources alone, as an answer does at its end:
 * links, and names without one, joined by " · ". */
function isSources(paragraph: string): boolean {
  const parts = paragraph.split(' · ');
  return parts.some((p) => link.test(p)) && parts.every((p) => link.test(p) || !p.includes('\n'));
}

/** The ids of the person's own mails a text links to, each once. */
export function answerMailIds(markdown: string): string[] {
  const ids: string[] = [];
  for (const m of markdown.matchAll(mailLink)) {
    const id = m[1];
    if (id !== undefined && !ids.includes(id)) ids.push(id);
    if (ids.length === maxMails) break;
  }
  return ids;
}

/** An answer as the text of a reply: without the paragraph that names its
 * sources, and with each link to a mail as its text. The person edits it
 * before it becomes a draft. */
export function replyText(markdown: string): string {
  const paragraphs = markdown.trim().split(/\n{2,}/);
  const last = paragraphs.at(-1) ?? '';
  if (paragraphs.length > 1 && isSources(last)) paragraphs.pop();
  return paragraphs
    .join('\n\n')
    .replace(/\[((?:\\.|[^\]\\])*)\]\(https:\/\/mail\.google\.com\/[^)\s]*\)/g, (_, text: string) =>
      text.replace(/\\(.)/g, '$1'),
    )
    .trim();
}

interface Party {
  name?: string;
  email: string;
}

/** Whom a reply to a mail goes to, as the server addresses it: where the
 * mail wants its answers, else who sent it (everyone it went to when the
 * person sent it themself), with all everyone else as copies, never the
 * person, each once. */
export function replyRecipients(
  mail: { from: Party; replyTo?: Party[]; to: Party[]; cc?: Party[] },
  self: string,
  all: boolean,
): { to: Party[]; cc: Party[] } {
  const same = (a: Party, b: string) => a.email.toLowerCase() === b.toLowerCase();
  const others = (list: Party[]) =>
    list.filter((p, i) => !same(p, self) && list.findIndex((other) => same(other, p.email)) === i);
  const wanted = others(mail.replyTo ?? []);
  const to = same(mail.from, self) ? others(mail.to) : wanted.length > 0 ? wanted : [mail.from];
  const cc: Party[] = [];
  for (const p of all ? [...mail.to, ...(mail.cc ?? [])] : []) {
    if (!same(p, self) && ![...to, ...cc].some((o) => same(o, p.email))) cc.push(p);
  }
  return { to, cc };
}
