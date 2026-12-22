// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { accountWith } from './accounts';

type MyMail = components['schemas']['MyMail'];
type Composed = components['schemas']['MyMailComposed'];
type Outgoing = components['schemas']['MyMailOutgoing'];

// The person's own Gmail as the server reads it in their name, once they
// connected a Google account with their mail: two mails, newest first.

const link = (id: string) => `https://mail.google.com/mail/?authuser=ada%40example.org#all/${id}`;

const mails: { mail: MyMail; text: string }[] = [
  {
    mail: {
      id: '18c0ffee00000002',
      threadId: '18c0ffee00000001',
      from: { name: 'Grace Hopper', email: 'grace@customer.example' },
      to: [{ name: 'Ada Lovelace', email: 'ada@example.org' }],
      subject: 'Offer for 40 seats',
      date: '2026-12-01T09:00:00Z',
      snippet: 'Thanks for the offer. Can we start in January with 40 seats?',
      link: link('18c0ffee00000002'),
      attachments: [{ id: 'ANGjdJ8seats', name: 'seats.txt', type: 'text/plain', size: 24 }],
    },
    text: 'Hi Ada,\n\nThanks for the offer. Can we start in January with 40 seats?\nThe invoice should go to our Vienna office.\n\nBest,\nGrace',
  },
  {
    mail: {
      id: '18c0ffee00000003',
      threadId: '18c0ffee00000003',
      from: { name: 'Bob Builder', email: 'bob@example.org' },
      to: [{ name: 'Ada Lovelace', email: 'ada@example.org' }],
      subject: 'Release notes draft',
      date: '2026-11-28T15:30:00Z',
      snippet: 'Here is the draft for 0.2, please have a look before Friday.',
      link: link('18c0ffee00000003'),
    },
    text: 'Here is the draft for 0.2, please have a look before Friday.',
  },
];

// The person's own grant, as on the server (connections.ReachFor): drafts
// go into the account the mail is read in.
const allowed = (url: string) => accountWith('personalMail', url) !== undefined;
const drafting = (url: string) => {
  const account = accountWith('personalMail', url);
  return account !== undefined && accountWith('personalMailDrafts', url, account) !== undefined;
};
const read = (url: string) => {
  const account = accountWith('personalMail', url);
  return account === undefined ? {} : { account };
};

/** A reply to a mail, as the server addresses it from Ada's mailbox. */
function reply(mail: MyMail, replyAll: boolean) {
  // Every mail here is to Ada from someone else.
  const to = mail.replyTo ?? [mail.from];
  const others = [...mail.to, ...(mail.cc ?? [])];
  const cc = replyAll
    ? others.filter((p) => !['ada@example.org', ...to.map((t) => t.email)].includes(p.email))
    : [];
  return {
    threadId: mail.threadId,
    to,
    ...(cc.length > 0 ? { cc } : {}),
    subject: /^re:/i.test(mail.subject) ? mail.subject : `Re: ${mail.subject}`,
  };
}

/** A draft or a sent mail: a reply to the mail it names, else a new one
 * to whom it names; undefined for a mail not in the mailbox. */
function compose(o: Outgoing, n: number, as: 'draft' | 'sent'): Composed | undefined {
  const id = `${as === 'draft' ? 'r' : 's'}-${String(n)}`;
  let parts: Omit<Composed, 'id' | 'link' | 'account'>;
  if (o.mailId === undefined) {
    parts = {
      to: (o.to ?? []).map((email) => ({ email })),
      ...(o.cc?.length ? { cc: o.cc.map((email) => ({ email })) } : {}),
      subject: o.subject ?? '',
    };
  } else {
    const found = mails.find((m) => m.mail.id === o.mailId);
    if (!found) return undefined;
    parts = reply(found.mail, o.replyAll ?? false);
  }
  const link =
    as === 'draft'
      ? `https://mail.google.com/mail/?authuser=ada%40example.org#drafts?compose=m-draft-${String(n)}`
      : `https://mail.google.com/mail/?authuser=ada%40example.org#sent/${id}`;
  return { id, ...parts, link, account: 'ada@example.org' };
}

/** The mails sent so far, for the tests. */
export const sent: { mailId: string; text: string }[] = [];
/** The drafts kept so far, for the tests. */
export const keptDrafts: { mailId: string; text: string }[] = [];

export const myMailHandlers = [
  http.get('/my-mail', ({ request, response }) =>
    response(200).json({ connected: allowed(request.url), drafts: drafting(request.url) }),
  ),
  http.post('/my-mail/drafts', async ({ request, response }) => {
    const body = await request.json();
    if (!drafting(request.url)) return response('default').json(problem(409), { status: 409 });
    const out = compose(body, keptDrafts.length + 1, 'draft');
    if (!out) return response('default').json(problem(404), { status: 404 });
    keptDrafts.push({ mailId: body.mailId ?? '', text: body.text });
    return response(201).json(out);
  }),
  http.post('/my-mail/messages', async ({ request, response }) => {
    const body = await request.json();
    if (accountWith('personalMailSend', request.url, body.account) === undefined)
      return response('default').json(problem(409), { status: 409 });
    const out = compose(body, sent.length + 1, 'sent');
    if (!out) return response('default').json(problem(404), { status: 404 });
    sent.push({ mailId: body.mailId ?? '', text: body.text });
    return response(201).json(out);
  }),
  http.post('/my-mail/labels', async ({ request, response }) => {
    const body = await request.json();
    const account = accountWith('personalMailModify', request.url, body.account);
    if (account === undefined) return response('default').json(problem(409), { status: 409 });
    const id = body.mailId ?? body.threadId ?? '';
    return response(200).json({ account, link: link(id) });
  }),
  http.get('/my-mail/messages', ({ request, response }) => {
    if (!allowed(request.url)) return response('default').json(problem(409), { status: 409 });
    const q = (new URL(request.url).searchParams.get('q') ?? '').toLowerCase();
    const found = mails.filter(({ mail }) =>
      `${mail.subject} ${mail.from.name ?? ''} ${mail.snippet ?? ''}`.toLowerCase().includes(q),
    );
    return response(200).json({ ...read(request.url), items: found.map((m) => m.mail) });
  }),
  http.get('/my-mail/messages/{mailId}', ({ params, request, response }) => {
    if (!allowed(request.url)) return response('default').json(problem(409), { status: 409 });
    const found = mails.find((m) => m.mail.id === params.mailId);
    if (!found) return response('default').json(problem(404), { status: 404 });
    return response(200).json({
      ...read(request.url),
      mail: found.mail,
      text: found.text,
      cut: false,
    });
  }),
  http.get(
    '/my-mail/messages/{mailId}/attachments/{attachmentId}',
    ({ params, request, response }) => {
      if (!allowed(request.url)) return response('default').json(problem(409), { status: 409 });
      const file = mails
        .find((m) => m.mail.id === params.mailId)
        ?.mail.attachments?.find((a) => a.id === params.attachmentId);
      if (!file) return response('default').json(problem(404), { status: 404 });
      return response(200).json({
        ...read(request.url),
        attachment: file,
        text: '40 seats from 1 January',
        cut: false,
      });
    },
  ),
  http.get('/my-mail/threads/{threadId}', ({ params, request, response }) => {
    if (!allowed(request.url)) return response('default').json(problem(409), { status: 409 });
    const found = mails.filter((m) => m.mail.threadId === params.threadId).reverse();
    if (found.length === 0) return response('default').json(problem(404), { status: 404 });
    return response(200).json({
      items: found.map((m) => ({ mail: m.mail, text: m.text, cut: false })),
    });
  }),
];
