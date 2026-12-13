// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { accountWith } from './accounts';

type Structure = components['schemas']['DocumentStructure'];
type Kind = components['schemas']['DocumentKind'];

// The person's Docs, Sheets and Slides as the server reads and edits them
// at Google, once an account of theirs lets Aiyori edit documents: the
// offer as a document, the price list as a spreadsheet, any other id as a
// presentation of one slide.

const links: Record<Kind, string> = {
  document: 'https://docs.google.com/document/d/',
  spreadsheet: 'https://docs.google.com/spreadsheets/d/',
  presentation: 'https://docs.google.com/presentation/d/',
};

function structure(kind: Kind, id: string, account: string): Structure {
  const base = { account, kind, link: `${links[kind]}${id}/edit`, cut: false };
  switch (kind) {
    case 'document':
      return {
        ...base,
        title: 'Offer ACME 2027',
        end: 72,
        blocks: [
          { start: 1, end: 12, style: 'TITLE', table: false, text: 'Offer ACME\n' },
          {
            start: 12,
            end: 72,
            style: 'NORMAL_TEXT',
            table: false,
            text: '120 seats at 10 EUR a month, from January.\n',
          },
        ],
      };
    case 'spreadsheet':
      return {
        ...base,
        title: 'Price list',
        sheets: [{ id: 0, title: 'Prices', rows: 1000, columns: 26 }],
        ranges: [
          {
            range: 'Prices!A1:B3',
            values: [
              ['item', 'price'],
              ['seat', '10'],
              ['support', '200'],
            ],
          },
        ],
      };
    case 'presentation':
      return {
        ...base,
        title: 'Kick-off',
        slides: [{ id: 'p1', elements: [{ id: 'p1_title', kind: 'TITLE', text: 'Kick-off\n' }] }],
      };
  }
}

export const documentHandlers = [
  http.get('/documents/{fileId}', ({ params, request, response }) => {
    const account = accountWith('documents', request.url);
    if (account === undefined) return response('default').json(problem(409), { status: 409 });
    const kind = (new URL(request.url).searchParams.get('kind') ?? 'document') as Kind;
    return response(200).json(structure(kind, params.fileId, account));
  }),
  http.post('/documents/{fileId}/edits', async ({ params, request, response }) => {
    const body = await request.json();
    const account = accountWith('documents', request.url, body.account);
    if (account === undefined) return response('default').json(problem(409), { status: 409 });
    if (body.edits.length === 0) return response('default').json(problem(422), { status: 422 });
    return response(200).json({
      account,
      link: `${links[body.kind]}${params.fileId}/edit`,
      edits: body.edits.length,
    });
  }),
];
