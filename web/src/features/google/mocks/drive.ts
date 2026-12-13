// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { accountWith } from './accounts';

type DriveFile = components['schemas']['DriveFile'];

// Google Drive as the server reads it in the person's name: three files
// they can open, a document, a shared drive's spreadsheet and a PDF. A
// person reads it once they added Drive, and changes it only through an
// account of theirs that allows it.

const files: DriveFile[] = [
  {
    id: 'mock-offer',
    name: 'Offer ACME 2027',
    mimeType: 'application/vnd.google-apps.document',
    link: 'https://docs.google.com/document/d/mock-offer/edit',
    owner: 'Bob Builder',
    modifiedAt: '2026-11-30T10:00:00Z',
    sharedDrive: false,
  },
  {
    id: 'mock-prices',
    name: 'Price list',
    mimeType: 'application/vnd.google-apps.spreadsheet',
    link: 'https://docs.google.com/spreadsheets/d/mock-prices/edit',
    modifiedAt: '2026-11-28T08:30:00Z',
    sharedDrive: true,
  },
  {
    id: 'mock-contract',
    name: 'Contract ACME.pdf',
    mimeType: 'application/pdf',
    link: 'https://drive.google.com/file/d/mock-contract/view',
    owner: 'Ada Lovelace',
    modifiedAt: '2026-11-20T14:00:00Z',
    sharedDrive: false,
  },
];

/** The type Google gives a new file of each kind. */
const kinds: Record<components['schemas']['DriveFileRequest']['kind'], string> = {
  document: 'application/vnd.google-apps.document',
  spreadsheet: 'application/vnd.google-apps.spreadsheet',
  presentation: 'application/vnd.google-apps.presentation',
  folder: 'application/vnd.google-apps.folder',
  text: 'text/plain',
};

const texts: Record<string, string> = {
  'mock-offer': 'Offer for ACME: 120 seats at 10 EUR a month, from January.',
  'mock-prices': 'item,price\nseat,10\nsupport,200\n',
  'mock-contract': 'Contract between ACME and us, signed 2026-11-20.',
};

// The account read: the one named, else the first with Drive.
const own = (url: string) => accountWith('drive', url);
const noDrive = { status: 409 } as const;

export const driveHandlers = [
  http.get('/drive', ({ request, response }) =>
    response(200).json({ connected: own(request.url) !== undefined }),
  ),
  http.get('/drive/files', ({ request, response }) => {
    const account = own(request.url);
    if (account === undefined) return response('default').json(problem(409), noDrive);
    const q = (new URL(request.url).searchParams.get('q') ?? '').toLowerCase();
    const words = q.split(/\s+/).filter(Boolean);
    const found = files.filter((f) =>
      words.every(
        (w) => f.name.toLowerCase().includes(w) || (texts[f.id] ?? '').toLowerCase().includes(w),
      ),
    );
    return response(200).json({ account, items: found });
  }),
  http.get('/drive/files/{fileId}', ({ params, request, response }) => {
    if (own(request.url) === undefined) return response('default').json(problem(409), noDrive);
    const file = files.find((f) => f.id === params.fileId);
    if (!file) return response('default').json(problem(404), { status: 404 });
    return response(200).json(file);
  }),
  http.get('/drive/files/{fileId}/text', ({ params, request, response }) => {
    const file = files.find((f) => f.id === params.fileId);
    const account = own(request.url);
    if (account === undefined || !file)
      return response('default').json(problem(404), { status: 404 });
    return response(200).json({
      account,
      file,
      text: texts[file.id] ?? '',
      cut: false,
    });
  }),
  http.post('/drive/files', async ({ request, response }) => {
    const body = await request.json();
    const account = accountWith('driveWrite', request.url, body.account);
    if (account === undefined) return response('default').json(problem(409), noDrive);
    const id = `mock-new-${String(files.length)}`;
    const file: DriveFile = {
      id,
      name: body.name,
      mimeType: kinds[body.kind],
      link: `https://drive.google.com/file/d/${id}/view`,
      owner: 'Ada Lovelace',
      modifiedAt: new Date().toISOString(),
      sharedDrive: false,
    };
    files.push(file);
    texts[id] = body.text ?? '';
    return response(201).json({ account, file });
  }),
  http.patch('/drive/files/{fileId}', async ({ params, request, response }) => {
    const body = await request.json();
    const account = accountWith('driveWrite', request.url, body.account);
    if (account === undefined) return response('default').json(problem(409), noDrive);
    const file = files.find((f) => f.id === params.fileId);
    if (!file) return response('default').json(problem(404), { status: 404 });
    if (body.name !== undefined) file.name = body.name;
    if (body.text !== undefined) texts[file.id] = body.text;
    file.modifiedAt = new Date().toISOString();
    return response(200).json({ account, file });
  }),
];
