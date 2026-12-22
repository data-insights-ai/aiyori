// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { act, render, renderHook, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import i18next from 'i18next';
import { http as mswHttp } from 'msw';

import { Outlet } from '@tanstack/react-router';
import { mockLastUpload, mockScanned, mockScanUploads, mockUploadCount } from './mocks/attachments';
import { SignedInTopics } from '../../realtime/useTopic';
import { me } from '../chat/mocks/chatState';
import { server } from '../../mocks/server';
import {
  chatPages,
  engineering,
  general,
  openAdd,
  releaseThread,
  renderChat,
} from '../chat/testing';
import { formatSize } from './format';
import { createQueryClient } from '../../app/queryClient';
import { preloadSlots, slot } from '../slots';
import { useDraftAttachments } from './composer';
import { PendingAttachments } from './composer/PendingAttachments';
import type { Draft } from './composer/useDraftAttachments';
import { type ReactNode, useEffect } from 'react';

import { loadPdf } from './pdf/document';
import { pdfTask } from '../../test/pdf';

const png = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]);

// The chooser's input, hidden behind the attach button in the "+" of the
// first composer in scope.
async function fileInput(scope: HTMLElement = document.body): Promise<HTMLInputElement> {
  await screen.findAllByRole('button', { name: 'Add' });
  await openAdd(scope);
  const input = document.querySelector<HTMLInputElement>('[role="dialog"] input[type="file"]');
  if (!input) throw new Error('no file input');
  return input;
}

/** Sends files without text in #general, once each is ready. */
async function sendFiles(files: File[]) {
  await userEvent.upload(await fileInput(), files);
  const pending = screen.getByRole('list', { name: 'Files for this message' });
  // findAll resolves on the first ready file; every file has to be.
  await waitFor(() => {
    expect(within(pending).getAllByText('ready')).toHaveLength(files.length);
  });
  await userEvent.click(screen.getByRole('button', { name: 'Send' }));
}

test('an image and a file are sent without text; the image opens large', async () => {
  renderChat(`/channels/${general}`);
  const list = await screen.findByRole('feed', { name: 'Messages' });
  await sendFiles([
    new File([png], 'photo.png', { type: 'image/png' }),
    new File(['quarterly numbers'], 'report.txt', { type: 'text/plain' }),
  ]);

  const enlarge = await within(list).findByRole('button', { name: 'Show photo.png larger' });
  const card = within(list).getByRole('link', { name: /report\.txt/ });
  expect(card).toHaveTextContent('17 bytes, text/plain');
  expect(card).toHaveAttribute('download', 'report.txt');
  expect(screen.queryByRole('list', { name: 'Files for this message' })).not.toBeInTheDocument();

  await userEvent.click(enlarge);
  const dialog = screen.getByRole('dialog', { name: 'photo.png' });
  const image = within(dialog).getByRole('img', { name: 'photo.png' });
  // It opens fitted to the window and zooms in place, no download needed.
  expect(within(dialog).getByRole('button', { name: 'Zoom out' })).toBeDisabled();
  await userEvent.click(within(dialog).getByRole('button', { name: 'Zoom in' }));
  await waitFor(() => {
    expect(image.parentElement?.style.transform).toMatch(/scale\((?!1\))/);
  });
  expect(within(dialog).getByRole('button', { name: 'Zoom out' })).toBeEnabled();
  await userEvent.click(within(dialog).getByRole('button', { name: 'Close' }));
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
});

/** The head of a PNG of width by height pixels, as far as its size. */
function pngHead(width: number, height: number): Uint8Array<ArrayBuffer> {
  const head = new Uint8Array(24);
  head.set([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 13, 0x49, 0x48, 0x44, 0x52]);
  const view = new DataView(head.buffer);
  view.setUint32(16, width);
  view.setUint32(20, height);
  return head;
}

test('the feed shows an image by its thumbnail, at its size, and opens the original', async () => {
  renderChat(`/channels/${general}`);
  const list = await screen.findByRole('feed', { name: 'Messages' });
  await sendFiles([new File([pngHead(1200, 600)], 'wide.png', { type: 'image/png' })]);
  const enlarge = await within(list).findByRole('button', { name: 'Show wide.png larger' });
  const preview = enlarge.querySelector('img');
  expect(preview?.getAttribute('src')).toMatch(/\/api\/v1\/attachments\/[\w-]+\/thumbnail$/);
  expect(preview).toHaveAttribute('width', '480');
  expect(preview).toHaveAttribute('height', '240');
  await userEvent.click(enlarge);
  const dialog = screen.getByRole('dialog', { name: 'wide.png' });
  expect(within(dialog).getByRole('img', { name: 'wide.png' }).getAttribute('src')).toMatch(
    /\/content$/,
  );
});

test('the images of a message are paged through in the viewer, by buttons and arrow keys', async () => {
  renderChat(`/channels/${general}`);
  const list = await screen.findByRole('feed', { name: 'Messages' });
  await sendFiles([
    new File([png], 'one.png', { type: 'image/png' }),
    new File([png], 'two.png', { type: 'image/png' }),
  ]);

  await userEvent.click(await within(list).findByRole('button', { name: 'Show one.png larger' }));
  let dialog = screen.getByRole('dialog', { name: 'one.png' });
  expect(within(dialog).getByText('1 of 2')).toBeInTheDocument();
  expect(within(dialog).getByRole('button', { name: 'Previous image' })).toBeDisabled();
  await userEvent.click(within(dialog).getByRole('button', { name: 'Next image' }));
  dialog = screen.getByRole('dialog', { name: 'two.png' });
  expect(within(dialog).getByRole('img', { name: 'two.png' })).toBeInTheDocument();
  expect(within(dialog).getByRole('button', { name: 'Next image' })).toBeDisabled();
  await userEvent.keyboard('{ArrowLeft}');
  expect(screen.getByRole('dialog', { name: 'one.png' })).toBeInTheDocument();
  await userEvent.keyboard('{ArrowRight}');
  expect(screen.getByRole('dialog', { name: 'two.png' })).toBeInTheDocument();
});

test('a removed or too large file is not sent', async () => {
  renderChat(`/channels/${general}`);
  await screen.findByRole('feed', { name: 'Messages' });
  const big = new File(['x'], 'huge.bin');
  Object.defineProperty(big, 'size', { value: 26 * 1024 * 1024 });
  await userEvent.upload(await fileInput(), [
    big,
    new File(['a'], 'a.txt', { type: 'text/plain' }),
  ]);
  const pending = screen.getByRole('list', { name: 'Files for this message' });
  expect(await within(pending).findByText('too large')).toBeInTheDocument();
  await within(pending).findByText('ready');
  await userEvent.click(screen.getByRole('button', { name: 'Remove a.txt' }));
  expect(within(pending).queryByText('a.txt')).not.toBeInTheDocument();
});

test('sizes read in the reader’s language, with plural bytes, KB and MB', () => {
  const size = (bytes: number, language: string) =>
    formatSize(bytes, i18next.getFixedT(language), language);
  expect(size(1, 'en')).toBe('1 byte');
  expect(size(739, 'en')).toBe('739 bytes');
  expect(size(739, 'de')).toBe('739 Byte');
  expect(size(739, 'es')).toBe('739 bytes');
  expect(size(1536, 'en')).toBe('1.5 KB');
  expect(size(1536, 'es')).toBe('1,5 KB');
  expect(size(3_355_443, 'de')).toBe('3,2 MB');
  expect(size(25 * 1024 * 1024, 'en')).toBe('25 MB');
});

test('a message takes at most ten files, and says so', async () => {
  renderChat(`/channels/${general}`);
  const many = Array.from({ length: 11 }, (_, i) => new File(['x'], `f${i.toString()}.txt`));
  await userEvent.upload(await fileInput(), many);
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'A message holds at most 10 files; the others were left out.',
  );
  const pending = screen.getByRole('list', { name: 'Files for this message' });
  expect(within(pending).getAllByRole('listitem')).toHaveLength(10);
});

test('a file taken out while it uploads is deleted once it arrives', async () => {
  let deleted = 0;
  let arrive: () => void = () => undefined;
  const gate = new Promise<void>((resolve) => {
    arrive = resolve;
  });
  server.use(
    mswHttp.post('*/api/v1/channels/:channelId/attachments', async () => {
      await gate;
    }),
    mswHttp.delete('*/api/v1/attachments/:attachmentId', () => {
      deleted += 1;
    }),
  );
  renderChat(`/channels/${general}`);
  const before = mockUploadCount();
  await userEvent.upload(await fileInput(), [new File(['a'], 'a.txt', { type: 'text/plain' })]);
  await screen.findByText('uploading…');
  await userEvent.click(screen.getByRole('button', { name: 'Remove a.txt' }));
  arrive();
  await waitFor(() => {
    expect(deleted).toBe(1);
  });
  expect(mockUploadCount()).toBe(before);
  expect(screen.queryByText('a.txt')).not.toBeInTheDocument();
});

test('a reply in a thread carries files too', async () => {
  renderChat(`/channels/${engineering}?thread=${releaseThread}`);
  const thread = await screen.findByRole('region', { name: 'Thread' });
  await userEvent.upload(await fileInput(thread), [
    new File(['the log'], 'build.log', { type: 'text/plain' }),
  ]);
  const pending = within(thread).getByRole('list', { name: 'Files for this message' });
  await within(pending).findByText('ready');
  await userEvent.click(within(thread).getByRole('button', { name: 'Send' }));
  const replies = within(thread).getByRole('feed', { name: 'Replies' });
  expect(await within(replies).findByRole('link', { name: /build\.log/ })).toBeInTheDocument();
});

test('the demo shows an image and a PDF in #engineering', async () => {
  renderChat(`/channels/${engineering}`);
  const list = await screen.findByRole('feed', { name: 'Messages' });
  expect(
    await within(list).findByRole('button', { name: 'Show build-times.png larger' }),
  ).toBeInTheDocument();
  expect(
    within(list).getByRole('button', { name: /^release-checklist-v0\.4\.pdf/ }),
  ).toHaveTextContent('application/pdf');
});

test('a PDF opens in the viewer and pages; it still downloads, there and on its card', async () => {
  renderChat(`/channels/${engineering}`);
  const list = await screen.findByRole('feed', { name: 'Messages' });
  const name = 'release-checklist-v0.4.pdf';
  expect(await within(list).findByRole('link', { name: `Download ${name}` })).toHaveAttribute(
    'download',
    name,
  );

  await userEvent.click(
    within(list).getByRole('button', { name: /^release-checklist-v0\.4\.pdf/ }),
  );
  const dialog = screen.getByRole('dialog', { name });
  expect(await within(dialog).findByRole('img', { name: `${name}, page 1` })).toBeInTheDocument();
  // The viewer opened the attachment's own bytes, a PDF.
  const opened = vi.mocked(loadPdf).mock.lastCall?.[0];
  expect(new TextDecoder().decode(opened?.slice(0, 5))).toBe('%PDF-');
  expect(within(dialog).getByText('Page 1 of 3')).toBeInTheDocument();
  await userEvent.click(within(dialog).getByRole('button', { name: 'Next page' }));
  expect(within(dialog).getByRole('img', { name: `${name}, page 2` })).toBeInTheDocument();
  await userEvent.keyboard('{PageDown}');
  expect(within(dialog).getByText('Page 3 of 3')).toBeInTheDocument();
  expect(within(dialog).getByRole('button', { name: 'Next page' })).toBeDisabled();
  expect(within(dialog).getByRole('link', { name: 'Download' })).toHaveAttribute('download', name);
  await userEvent.click(within(dialog).getByRole('button', { name: 'Close' }));
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
});

test.each([
  ['InvalidPDFException', 'This PDF can’t be shown. Download it to open it in another app.'],
  [
    'PasswordException',
    'This PDF is protected by a password. Download it to open it with the password.',
  ],
])('a PDF that does not open (%s) says so and offers its download', async (error, says) => {
  vi.mocked(loadPdf).mockImplementationOnce(() =>
    Promise.resolve(pdfTask(Promise.reject(Object.assign(new Error(error), { name: error })))),
  );
  renderChat(`/channels/${engineering}`);
  const list = await screen.findByRole('feed', { name: 'Messages' });
  const name = 'release-checklist-v0.4.pdf';
  await userEvent.click(
    await within(list).findByRole('button', { name: /^release-checklist-v0\.4\.pdf/ }),
  );
  const dialog = screen.getByRole('dialog', { name });
  expect(await within(dialog).findByRole('alert')).toHaveTextContent(says);
  expect(within(dialog).getByRole('link', { name: 'Download' })).toHaveAttribute('download', name);
  expect(within(dialog).queryByRole('button', { name: 'Zoom in' })).not.toBeInTheDocument();
});

test('in an encrypted channel a file the draft lets go drops its key', async () => {
  await preloadSlots();
  const sealing = slot('sealing')[0];
  if (!sealing) throw new Error('no sealing');
  const forget = vi.spyOn(sealing, 'forget');
  const client = createQueryClient();
  const { result } = renderHook(() => useDraftAttachments(general, undefined, true), {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  });
  const ready = async () => {
    await waitFor(() => {
      expect(result.current.ids).toHaveLength(1);
    });
    return result.current.ids[0];
  };
  act(() => {
    result.current.add([new File(['secret'], 'a.txt', { type: 'text/plain' })]);
  });
  const removed = await ready();
  act(() => {
    result.current.remove(result.current.files[0]?.key ?? '');
  });
  expect(forget).toHaveBeenCalledWith(removed);
});

test('a file uploaded before the channel became encrypted is named, to be attached again', async () => {
  const queries = createQueryClient();
  let draft: Draft | undefined;
  function Files({ sealed }: { sealed: boolean }) {
    const files = useDraftAttachments(general, undefined, sealed);
    useEffect(() => {
      draft = files;
    });
    return <PendingAttachments draft={files} />;
  }
  const at = (sealed: boolean) => (
    <QueryClientProvider client={queries}>
      <Files key={String(sealed)} sealed={sealed} />
    </QueryClientProvider>
  );
  const attach = async () => {
    act(() => draft?.add([new File(['plan'], 'plan.txt', { type: 'text/plain' })]));
    expect(await screen.findByText('ready')).toBeInTheDocument();
    expect(draft?.refused).toBe(false);
  };
  const { rerender } = render(at(false));
  await attach();
  // The channel becomes encrypted: another composer, the same files.
  rerender(at(true));
  expect(screen.getByText('not encrypted: attach it again')).toBeInTheDocument();
  expect(draft?.ids).toEqual([]);
  expect(draft?.refused).toBe(true);
  act(() => draft?.hold());
  expect(
    screen.getByText(
      'Not sent: the channel is encrypted now, and plan.txt was attached before that. Remove it and attach it again.',
    ),
  ).toBeInTheDocument();
  // Attached again, it is encrypted and goes.
  await userEvent.click(screen.getByRole('button', { name: 'Remove plan.txt' }));
  await attach();
});

// Uploads while the workspace scans for malware, on the mocks: each waits
// for the scanner (mockScanned), which the server tells as
// attachment.scanned; the page refetches, never polls.

/** The realtime topics, which carry attachment.scanned. */
function WithTopics() {
  return (
    <>
      <SignedInTopics me={me()} />
      <Outlet />
    </>
  );
}

async function uploadScanned(file: File) {
  mockScanUploads(true);
  renderChat(`/channels/${general}`, chatPages, WithTopics);
  await screen.findAllByRole('button', { name: 'Add' });
  await openAdd(document.body);
  const input = document.querySelector<HTMLInputElement>('[role="dialog"] input[type="file"]');
  if (!input) throw new Error('no file input');
  await userEvent.upload(input, file);
  return screen.findByRole('list', { name: 'Files for this message' });
}

test('an upload the scanner blocks says so in the composer and is not sent', async () => {
  const pending = await uploadScanned(new File(['X5O!P%@AP'], 'eicar.com', { type: 'text/plain' }));
  expect(await within(pending).findByText('checking for malware…')).toBeInTheDocument();
  act(() => {
    mockScanned(mockLastUpload(), { infected: true, threat: 'Eicar-Test-Signature' });
  });
  expect(await within(pending).findByText('blocked: malware found')).toBeInTheDocument();
});

test('a file being checked goes with its message, and opens once the scanner found it clean', async () => {
  const pending = await uploadScanned(
    new File(['quarterly numbers'], 'report.txt', { type: 'text/plain' }),
  );
  await within(pending).findByText('checking for malware…');
  await userEvent.click(screen.getByRole('button', { name: 'Send' }));
  const list = await screen.findByRole('feed', { name: 'Messages' });
  expect(
    await within(list).findByText(
      'Being checked for malware; it can be opened once the check is done.',
    ),
  ).toBeInTheDocument();
  expect(within(list).queryByRole('link', { name: /report\.txt/ })).not.toBeInTheDocument();
  act(() => {
    mockScanned(mockLastUpload(), { infected: false });
  });
  const card = await within(list).findByRole('link', { name: /report\.txt/ });
  expect(card).toHaveAttribute('download', 'report.txt');
  await waitFor(() => {
    expect(within(list).queryByText(/Being checked for malware/)).not.toBeInTheDocument();
  });
});
