// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { act, cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { http } from '../../mocks/http';
import { problem } from '../../mocks/problem';
import { server } from '../../mocks/server';
import { Outlet } from '@tanstack/react-router';

import { SignedInTopics } from '../../realtime/useTopic';
import { me, state } from '../chat/mocks/chatState';
import { chatPages, engineering, fieldText, renderChat } from '../chat/testing';
import { mockAccounts } from '../identity/mocks/identity';
import { DictationSettings as DictationAdminPage } from './DictationSettingsPanel';
import { mockTranscript, resetDictationMock } from './mocks/dictation';

// Dictation on the mocks (src/features/dictation/mocks/dictation.ts): the
// browser's recognition until an admin chooses otherwise; Ada, signed in,
// is an admin. jsdom has neither speech recognition nor a recorder, as
// Firefox has no recognition: each test installs the fakes it needs.

/** A fake of the browser's SpeechRecognition: the test says what it
 * hears (`hear`), and stopping ends it as a browser does. */
class FakeRecognition {
  static made: FakeRecognition[] = [];
  lang = '';
  continuous = false;
  interimResults = false;
  started = false;
  onresult: ((event: unknown) => void) | null = null;
  onerror: ((event: { error: string }) => void) | null = null;
  onend: (() => void) | null = null;
  constructor() {
    FakeRecognition.made.push(this);
  }
  start() {
    this.started = true;
  }
  stop() {
    this.end();
  }
  abort() {
    this.end();
  }
  private end() {
    if (!this.started) return;
    this.started = false;
    this.onend?.();
  }
  /** Results from index on: each a phrase and whether it is final. */
  hear(index: number, ...phrases: [string, boolean][]) {
    const results: unknown[] = [];
    results.length = index;
    for (const [transcript, isFinal] of phrases)
      results.push(Object.assign([{ transcript }], { isFinal }));
    act(() => {
      this.onresult?.({ resultIndex: index, results });
    });
  }
  fail(error: string) {
    act(() => {
      this.onerror?.({ error });
      this.end();
    });
  }
}

/** A fake MediaRecorder that hands over one chunk of WebM on stop. */
class FakeRecorder {
  static made = 0;
  static isTypeSupported = (type: string) => type.startsWith('audio/webm');
  state: 'inactive' | 'recording' = 'inactive';
  mimeType: string;
  stream: unknown;
  ondataavailable: ((event: { data: Blob }) => void) | null = null;
  onstop: (() => void) | null = null;
  constructor(stream: unknown, options: { mimeType?: string }) {
    FakeRecorder.made += 1;
    this.stream = stream;
    this.mimeType = options.mimeType ?? 'audio/webm';
  }
  start() {
    this.state = 'recording';
  }
  stop() {
    this.state = 'inactive';
    this.ondataavailable?.({ data: new Blob([new Uint8Array([0x1a, 0x45, 0xdf, 0xa3])]) });
    this.onstop?.();
  }
}

const stopTrack = vi.fn();

function withRecognition() {
  FakeRecognition.made = [];
  vi.stubGlobal('webkitSpeechRecognition', FakeRecognition);
}

function withRecorder() {
  vi.stubGlobal('MediaRecorder', FakeRecorder);
  Object.defineProperty(navigator, 'mediaDevices', {
    configurable: true,
    value: { getUserMedia: vi.fn().mockResolvedValue({ getTracks: () => [{ stop: stopTrack }] }) },
  });
}

/** A microphone the browser is still asking for: `grant` answers. */
function withPendingMicrophone() {
  withRecorder();
  FakeRecorder.made = 0;
  stopTrack.mockClear();
  let grant = () => {};
  let deny = () => {};
  const pending = new Promise((resolve, reject) => {
    grant = () => {
      resolve({ getTracks: () => [{ stop: stopTrack }] });
    };
    deny = () => {
      reject(new DOMException('denied', 'NotAllowedError'));
    };
  });
  Object.defineProperty(navigator, 'mediaDevices', {
    configurable: true,
    value: { getUserMedia: () => pending },
  });
  resetDictationMock({
    mode: 'service',
    baseUrl: 'https://api.example.org/v1',
    model: 'whisper-1',
  });
  return {
    grant: async () => {
      await act(async () => {
        grant();
        await pending;
      });
    },
    deny: async () => {
      await act(async () => {
        deny();
        await pending.catch(() => undefined);
      });
    },
  };
}

afterEach(() => {
  vi.unstubAllGlobals();
  Reflect.deleteProperty(navigator, 'mediaDevices');
  resetDictationMock();
});

/** The realtime topics, which carry dictation.changed. */
function WithTopics() {
  return (
    <>
      <SignedInTopics me={me()} />
      <Outlet />
    </>
  );
}

function renderAt(path: string, live = false) {
  renderChat(
    path,
    [...chatPages, { path: '/admin/dictation', component: DictationAdminPage }],
    live ? WithTopics : undefined,
  );
}

const composer = () => screen.findByRole('textbox', { name: 'Message #engineering' });
const dictate = () => screen.findByRole('button', { name: 'Dictate' });
const recognition = () => {
  const r = FakeRecognition.made.at(-1);
  if (!r) throw new Error('no recognition started');
  return r;
};

test('the browser writes down what it hears at the caret, guesses first, until a second press', async () => {
  withRecognition();
  renderAt(`/channels/${engineering}`);
  const field = await composer();
  const mic = await dictate();
  expect(mic).toHaveAttribute('aria-pressed', 'false');
  expect(mic).toHaveAccessibleDescription(
    "Dictate: your browser's speech recognition writes down what you say.",
  );
  await userEvent.click(mic);
  const r = recognition();
  expect(r.started && r.continuous && r.interimResults).toBe(true);
  expect(r.lang.slice(0, 2)).toBe('en');
  expect(mic).toHaveAttribute('aria-pressed', 'true');
  expect(screen.getByText('Listening. Speak now.')).toHaveAttribute('role', 'status');
  expect(field).toHaveFocus();
  r.hear(0, ['see you', false]);
  await waitFor(() => {
    expect(fieldText(field)).toBe('see you');
  });
  // The final text replaces the guess; the button stays Dictate, pressed.
  r.hear(0, ['See you tomorrow', true]);
  r.hear(1, ['at nine', false]);
  await waitFor(() => {
    expect(fieldText(field)).toBe('See you tomorrow at nine');
  });
  expect(screen.getByRole('button', { name: 'Dictate' })).toBe(mic);
  await userEvent.click(mic);
  expect(r.started).toBe(false);
  // Stopped with text: the same button is Send.
  expect(mic).toHaveAccessibleName('Send');
  expect(mic).not.toHaveAttribute('aria-pressed');
  expect(screen.queryByText('Listening. Speak now.')).toBeNull();
});

test('Escape and leaving the field stop the browser listening', async () => {
  withRecognition();
  renderAt(`/channels/${engineering}`);
  const field = await composer();
  await userEvent.click(await dictate());
  fireEvent.keyDown(field, { key: 'Escape' });
  expect(recognition().started).toBe(false);
  await userEvent.click(await dictate());
  expect(recognition().started).toBe(true);
  act(() => {
    field.blur();
  });
  expect(recognition().started).toBe(false);
  expect(await dictate()).toHaveAttribute('aria-pressed', 'false');
});

test('a microphone the browser does not allow is said so', async () => {
  withRecognition();
  renderAt(`/channels/${engineering}`);
  await composer();
  await userEvent.click(await dictate());
  recognition().fail('not-allowed');
  expect(
    await screen.findByText(
      'The browser did not allow the microphone. Allow it in the site settings to dictate.',
    ),
  ).toBeInTheDocument();
});

test('a browser without speech recognition (Firefox) offers no microphone: Send, greyed', async () => {
  renderAt(`/channels/${engineering}`);
  await composer();
  expect(screen.queryByRole('button', { name: 'Dictate' })).toBeNull();
  const send = screen.getByRole('button', { name: 'Send' });
  expect(send).toHaveAttribute('aria-disabled', 'true');
  expect(send).toHaveAccessibleDescription('Nothing to send yet.');
});

test('with dictation off there is no microphone, whatever the browser can', async () => {
  withRecognition();
  resetDictationMock({ mode: 'off' });
  renderAt(`/channels/${engineering}`);
  await composer();
  expect(screen.queryByRole('button', { name: 'Dictate' })).toBeNull();
  expect(screen.getByRole('button', { name: 'Send' })).toHaveAttribute('aria-disabled', 'true');
});

test('through the service the browser records, and the server’s text goes in at the caret', async () => {
  withRecorder();
  resetDictationMock({
    mode: 'service',
    baseUrl: 'https://api.example.org/v1',
    model: 'whisper-1',
  });
  let sent: { language: string | null; size: number } | undefined;
  server.events.on('request:start', ({ request }) => {
    if (!request.url.endsWith('/transcriptions') && !request.url.includes('/transcriptions?'))
      return;
    void request
      .clone()
      .arrayBuffer()
      .then((b) => {
        sent = { language: new URL(request.url).searchParams.get('language'), size: b.byteLength };
      });
  });
  renderAt(`/channels/${engineering}`);
  const field = await composer();
  const mic = await dictate();
  expect(mic).toHaveAccessibleDescription(
    'Dictate: the recording goes to api.example.org, which writes it down.',
  );
  await userEvent.click(mic);
  await waitFor(() => {
    expect(mic).toHaveAttribute('aria-pressed', 'true');
  });
  expect(screen.getByText('Recording')).toHaveAttribute('role', 'status');
  expect(screen.getByText('0:00')).toBeInTheDocument();
  await userEvent.click(mic);
  await waitFor(() => {
    expect(fieldText(field)).toBe(mockTranscript);
  });
  expect(sent).toEqual({ language: 'en', size: 4 });
  expect(stopTrack).toHaveBeenCalled();
  expect(mic).toHaveAccessibleName('Send');
  server.events.removeAllListeners();
});

test('a service that fails says so in the composer', async () => {
  withRecorder();
  resetDictationMock({
    mode: 'service',
    baseUrl: 'https://api.example.org/v1',
    model: 'whisper-1',
  });
  server.use(
    http.post('/transcriptions', ({ response }) =>
      response('default').json(problem(429), { status: 429 }),
    ),
  );
  renderAt(`/channels/${engineering}`);
  await composer();
  const mic = await dictate();
  await userEvent.click(mic);
  await waitFor(() => {
    expect(mic).toHaveAttribute('aria-pressed', 'true');
  });
  await userEvent.click(mic);
  expect(await screen.findByText(/wait|try again/i)).toBeInTheDocument();
});

test('an admin chooses the service with its address, model and key, which is never shown', async () => {
  renderAt('/admin/dictation');
  const section = within(await screen.findByRole('region', { name: 'How speech becomes text' }));
  expect(section.getByText('Browser')).toBeInTheDocument();
  expect(
    section.getByText("The browser maker's service (Google, Microsoft or Apple)"),
  ).toBeInTheDocument();
  await userEvent.click(section.getByRole('button', { name: 'Edit' }));
  await userEvent.click(section.getByRole('radio', { name: /^Service/ }));
  await userEvent.click(screen.getByRole('button', { name: 'Save dictation' }));
  // The browser's own check: the address and model are required.
  expect(section.getByLabelText(/Service address/)).toBeInvalid();
  await userEvent.type(section.getByLabelText(/Service address/), 'https://api.openai.com/v1/');
  await userEvent.type(section.getByLabelText(/Model/), 'whisper-1');
  await userEvent.type(section.getByLabelText('API key'), 'sk-test-key');
  await userEvent.click(screen.getByRole('button', { name: 'Save dictation' }));
  expect(await section.findByText('api.openai.com')).toBeInTheDocument();
  expect(section.getByText('Stored')).toBeInTheDocument();
  expect(section.getByText('whisper-1')).toBeInTheDocument();
  await userEvent.click(section.getByRole('button', { name: 'Edit' }));
  expect(section.getByLabelText('API key')).toHaveValue('');
  expect(section.getByText('A key is stored. Enter a new one to replace it.')).toBeInTheDocument();
  await userEvent.click(section.getByRole('radio', { name: /^Off/ }));
  await userEvent.click(screen.getByRole('button', { name: 'Save dictation' }));
  expect(await section.findByText('Nowhere')).toBeInTheDocument();
});

test('Send while the browser listens stops it and sends the final words only', async () => {
  withRecognition();
  renderAt(`/channels/${engineering}`);
  const field = await composer();
  await userEvent.click(await dictate());
  const r = recognition();
  r.hear(0, ['See you tomorrow', true]);
  r.hear(1, ['at ni', false]);
  await waitFor(() => {
    expect(fieldText(field)).toBe('See you tomorrow at ni');
  });
  fireEvent.keyDown(field, { key: 'Enter' });
  await waitFor(() => {
    expect(state.messages.at(-1)?.markdown).toBe('See you tomorrow');
  });
  expect(r.started).toBe(false);
  await waitFor(() => {
    expect(fieldText(field)).toBe('');
  });
});

test('Send while the service records stops it and writes the text into the draft, sending nothing', async () => {
  withRecorder();
  resetDictationMock({
    mode: 'service',
    baseUrl: 'https://api.example.org/v1',
    model: 'whisper-1',
  });
  renderAt(`/channels/${engineering}`);
  const field = await composer();
  const mic = await dictate();
  await userEvent.click(mic);
  await waitFor(() => {
    expect(mic).toHaveAttribute('aria-pressed', 'true');
  });
  const before = state.messages.length;
  fireEvent.keyDown(field, { key: 'Enter' });
  await waitFor(() => {
    expect(fieldText(field)).toBe(mockTranscript);
  });
  expect(state.messages).toHaveLength(before);
  expect(mic).toHaveAccessibleName('Send');
});

test('a guest gets no microphone in service mode, which the organization pays, but in the browser', async () => {
  withRecorder();
  withRecognition();
  const me = mockAccounts()[0];
  if (!me) throw new Error('nobody signed in');
  me.role = 'guest';
  try {
    resetDictationMock({
      mode: 'service',
      baseUrl: 'https://api.example.org/v1',
      model: 'whisper-1',
    });
    renderAt(`/channels/${engineering}`);
    await composer();
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Send' })).toHaveAttribute('aria-disabled', 'true');
    });
    expect(screen.queryByRole('button', { name: 'Dictate' })).toBeNull();
  } finally {
    me.role = 'admin';
  }
});

test('people who are no admins read where a recording goes, not the address or the model', async () => {
  resetDictationMock({
    mode: 'service',
    baseUrl: 'https://api.example.org/v1/private',
    model: 'whisper-1',
  });
  const me = mockAccounts()[0];
  if (!me) throw new Error('nobody signed in');
  me.role = 'member';
  try {
    const answer: unknown = await (await fetch('/api/v1/dictation-settings')).json();
    expect(answer).toEqual({ mode: 'service', host: 'api.example.org' });
  } finally {
    me.role = 'admin';
  }
});

test('a second press while the browser asks for the microphone cancels: nothing records, the microphone is released', async () => {
  const mic = withPendingMicrophone();
  renderAt(`/channels/${engineering}`);
  await composer();
  const button = await dictate();
  await userEvent.click(button);
  expect(button).toHaveAttribute('aria-pressed', 'true');
  await userEvent.click(button);
  expect(button).toHaveAttribute('aria-pressed', 'false');
  await mic.grant();
  expect(FakeRecorder.made).toBe(0);
  expect(stopTrack).toHaveBeenCalled();
});

test('leaving the conversation while the browser asks for the microphone releases it', async () => {
  const mic = withPendingMicrophone();
  renderAt(`/channels/${engineering}`);
  await composer();
  await userEvent.click(await dictate());
  cleanup();
  await mic.grant();
  expect(FakeRecorder.made).toBe(0);
  expect(stopTrack).toHaveBeenCalled();
});

test('a change of the mode while the browser asks for the microphone releases it', async () => {
  const mic = withPendingMicrophone();
  renderAt(`/channels/${engineering}`, true);
  await composer();
  await userEvent.click(await dictate());
  await act(async () => {
    await fetch('/api/v1/dictation-settings', {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ mode: 'off' }),
    });
  });
  await waitFor(() => {
    expect(screen.queryByRole('button', { name: 'Dictate' })).toBeNull();
  });
  await mic.grant();
  expect(FakeRecorder.made).toBe(0);
  expect(stopTrack).toHaveBeenCalled();
});

test('leaving the conversation while recording releases the microphone and sends nothing', async () => {
  withRecorder();
  stopTrack.mockClear();
  resetDictationMock({
    mode: 'service',
    baseUrl: 'https://api.example.org/v1',
    model: 'whisper-1',
  });
  let sent = 0;
  server.events.on('request:start', ({ request }) => {
    if (new URL(request.url).pathname.endsWith('/transcriptions')) sent += 1;
  });
  renderAt(`/channels/${engineering}`);
  await composer();
  const button = await dictate();
  await userEvent.click(button);
  await waitFor(() => {
    expect(button).toHaveAttribute('aria-pressed', 'true');
  });
  cleanup();
  expect(stopTrack).toHaveBeenCalled();
  expect(sent).toBe(0);
  server.events.removeAllListeners();
});

test('a microphone refused after a change of the mode leaves the button unpressed', async () => {
  const mic = withPendingMicrophone();
  renderAt(`/channels/${engineering}`, true);
  await composer();
  await userEvent.click(await dictate());
  const setMode = (mode: string) =>
    act(async () => {
      await fetch('/api/v1/dictation-settings', {
        method: 'PATCH',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ mode }),
      });
    });
  await setMode('off');
  await waitFor(() => {
    expect(screen.queryByRole('button', { name: 'Dictate' })).toBeNull();
  });
  await mic.deny();
  await setMode('service');
  expect(await dictate()).toHaveAttribute('aria-pressed', 'false');
});
