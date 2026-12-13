// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { TextArea } from '@data-insights-ai/ui';
import { onlineManager } from '@tanstack/react-query';
import { act, fireEvent, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';

import {
  applyUpdate,
  clearShellCaches,
  offerServerRelease,
  partFailed,
  reloadLatest,
  requireServerRelease,
  settleServerRelease,
  updateStore,
  watchTakeover,
  watchUpdates,
  typedText,
  watchStaleChunks,
  watchTyping,
} from './register';
import { updateMessage } from './rules';
import { PartFailure } from '../ui/PartBoundary';
import { OfflineStatus, UpdateDialog } from './WorkerNotices';

/** The notices as the app mounts them: the offline status in the shell,
 * the update dialog beside it (App.tsx). */
function WorkerNotices() {
  return (
    <>
      <OfflineStatus />
      <UpdateDialog />
    </>
  );
}

/** A worker whose state the test moves on, as the browser would. */
class FakeWorker extends EventTarget {
  postMessage = vi.fn();
  constructor(public state: ServiceWorkerState) {
    super();
  }
  move(state: ServiceWorkerState) {
    this.state = state;
    this.dispatchEvent(new Event('statechange'));
  }
}

class FakeRegistration extends EventTarget {
  installing: FakeWorker | null = null;
  waiting: FakeWorker | null = null;
  find(worker: FakeWorker) {
    this.installing = worker;
    this.dispatchEvent(new Event('updatefound'));
  }
}

const asWorker = (w: FakeWorker) => w as unknown as ServiceWorker;
const asRegistration = (r: FakeRegistration) => r as unknown as ServiceWorkerRegistration;

/** The page's container: which worker controls it, as the browser says. */
class FakeContainer extends EventTarget {
  constructor(public controller: ServiceWorker | null) {
    super();
  }
  /** A worker takes control, as clients.claim() or an update does. */
  claim() {
    this.controller = new FakeWorker('activated') as unknown as ServiceWorker;
    this.dispatchEvent(new Event('controllerchange'));
  }
}

const controlled = () => new FakeContainer(new FakeWorker('activated') as unknown as ServiceWorker);

test('a new version is announced once it is installed and waits', () => {
  const reg = new FakeRegistration();
  const onWaiting = vi.fn();
  watchUpdates(asRegistration(reg), controlled(), onWaiting);
  const next = new FakeWorker('installing');
  reg.find(next);
  expect(onWaiting).not.toHaveBeenCalled();
  next.move('installed');
  expect(onWaiting).toHaveBeenCalledWith(next);
});

test('a first-visit tab ignores the first install and the claim, then gets the update', () => {
  const reg = new FakeRegistration();
  const container = new FakeContainer(null);
  const onWaiting = vi.fn();
  const reload = vi.fn();
  watchUpdates(asRegistration(reg), container, onWaiting);
  watchTakeover(container, reload);
  const first = new FakeWorker('installing');
  reg.find(first);
  first.move('installed');
  container.claim();
  expect(onWaiting).not.toHaveBeenCalled();
  expect(updateStore.get()).toBeNull();

  // A release later, in the same tab.
  const next = new FakeWorker('installing');
  reg.find(next);
  next.move('installed');
  expect(onWaiting).toHaveBeenCalledWith(next);
  act(() => {
    container.claim();
  });
  expect(updateStore.get()).toBe('reload');
  expect(reload).not.toHaveBeenCalled();
});

test('a version already waiting when the page starts controlled is announced', () => {
  const later = new FakeRegistration();
  later.waiting = new FakeWorker('installed');
  const onWaiting = vi.fn();
  watchUpdates(asRegistration(later), controlled(), onWaiting);
  expect(onWaiting).toHaveBeenCalledWith(later.waiting);
});

test('the dialog reloads only when asked, after the new version took over', async () => {
  render(<WorkerNotices />);
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  const next = new FakeWorker('installed');
  act(() => {
    updateStore.set(asWorker(next));
  });
  const dialog = screen.getByRole('dialog', { name: 'New version available' });
  expect(next.postMessage).not.toHaveBeenCalled();
  await userEvent.click(within(dialog).getByRole('button', { name: 'Reload now' }));
  expect(next.postMessage).toHaveBeenCalledWith({ type: updateMessage });
});

test('while the update is required, the offer waits, and returns once it is settled', () => {
  render(<WorkerNotices />);
  act(() => {
    updateStore.set('reload');
    requireServerRelease(undefined);
  });
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  act(() => {
    settleServerRelease();
  });
  expect(screen.getByRole('dialog', { name: 'New version available' })).toBeVisible();
});

test("a server that fits again takes back the offer its release raised, not a worker's", () => {
  render(<WorkerNotices />);
  act(() => {
    requireServerRelease(undefined);
  });
  act(() => {
    settleServerRelease();
  });
  expect(updateStore.get()).toBeNull();
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  const next = new FakeWorker('installed');
  act(() => {
    updateStore.set(asWorker(next));
    settleServerRelease();
  });
  expect(screen.getByRole('dialog', { name: 'New version available' })).toBeVisible();
});

test('a new version asks in a dialog only; later leaves no notice above the page', async () => {
  render(<WorkerNotices />);
  act(() => {
    updateStore.set('reload');
  });
  const dialog = screen.getByRole('dialog', { name: 'New version available' });
  await userEvent.click(within(dialog).getByRole('button', { name: 'Later' }));
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  expect(screen.getByRole('status')).toBeEmptyDOMElement();
});

test('the tab that asked reloads once the new version controls it', () => {
  const container = controlled();
  const reload = vi.fn();
  watchTakeover(container, reload);
  applyUpdate(new FakeWorker('installed') as unknown as ServiceWorker);
  expect(reload).not.toHaveBeenCalled();
  container.claim();
  expect(reload).toHaveBeenCalledOnce();
});

test('another tab taken over by the new version offers a plain reload', () => {
  const container = controlled();
  const reload = vi.fn();
  watchTakeover(container, reload);
  render(<WorkerNotices />);
  act(() => {
    container.claim();
  });
  expect(reload).not.toHaveBeenCalled();
  expect(updateStore.get()).toBe('reload');
  expect(screen.getByRole('dialog', { name: 'New version available' })).toBeVisible();
});

test('offline shows a notice that goes when the connection returns', () => {
  render(<WorkerNotices />);
  expect(screen.queryByText('You are offline')).not.toBeInTheDocument();
  act(() => {
    onlineManager.setOnline(false);
  });
  expect(screen.getByText('You are offline')).toBeVisible();
  act(() => {
    onlineManager.setOnline(true);
  });
  expect(screen.queryByText('You are offline')).not.toBeInTheDocument();
});

test('signing out deletes every cache of the worker', async () => {
  const names = ['aiyori-shell-1', 'aiyori-shell-2'];
  const remove = vi.fn(() => Promise.resolve(true));
  vi.stubGlobal('caches', { keys: () => Promise.resolve(names), delete: remove });
  await clearShellCaches();
  expect(remove.mock.calls).toEqual([['aiyori-shell-1'], ['aiyori-shell-2']]);
});

test('a newer release on the server makes the worker look for its build at once', async () => {
  const update = vi.fn(() => Promise.resolve());
  offerServerRelease(Promise.resolve({ update }));
  await vi.waitFor(() => {
    expect(update).toHaveBeenCalledOnce();
  });
  // The worker announces the build once it waits; until then nothing is offered.
  expect(updateStore.get()).toBeNull();
});

test("a failed part takes an installed version at once, and the reload stays the person's", () => {
  const container = controlled();
  const reload = vi.fn();
  watchTakeover(container, reload);
  const next = new FakeWorker('installed');
  act(() => {
    updateStore.set(next as unknown as ServiceWorker);
  });
  partFailed(undefined);
  expect(next.postMessage).toHaveBeenCalledWith({ type: updateMessage });
  act(() => {
    container.claim();
  });
  expect(reload).not.toHaveBeenCalled();
  expect(updateStore.get()).toBe('reload');
});

test('a failed part has the worker look for a newer build, once', async () => {
  const update = vi.fn(() => Promise.resolve());
  partFailed(Promise.resolve({ update }));
  partFailed(Promise.resolve({ update }));
  await vi.waitFor(() => {
    expect(update).toHaveBeenCalledOnce();
  });
});

/** A page whose build file is gone, as Vite says it; returns whether the
 * page took it on (a reload) rather than leaving it to the boundary. */
function stalePage(typed: () => boolean = () => false) {
  const page = new EventTarget();
  const kept = new Map<string, string>();
  const storage = {
    getItem: (key: string) => kept.get(key) ?? null,
    setItem: (key: string, value: string) => void kept.set(key, value),
  };
  const reload = vi.fn();
  watchStaleChunks({ target: page, storage, reload, typed });
  const missing = (file: string) => {
    const event = Object.assign(new Event('vite:preloadError', { cancelable: true }), {
      payload: new Error(`Failed to fetch dynamically imported module: ${file}`),
    });
    page.dispatchEvent(event);
    return event.defaultPrevented;
  };
  return { reload, missing };
}

test('a build file that is gone loads the current release once per file, never in a loop', () => {
  const { reload, missing } = stalePage();
  expect(missing('/assets/InboxPage-old.js')).toBe(true);
  expect(reload).toHaveBeenCalledOnce();
  // The reload did not help: the error goes on to the part's boundary.
  expect(missing('/assets/InboxPage-old.js')).toBe(false);
  expect(reload).toHaveBeenCalledOnce();
  expect(missing('/assets/Settings-old.js')).toBe(true);
  expect(reload).toHaveBeenCalledTimes(2);
});

test('with typed text in the composer, a build file that is gone offers the reload instead', () => {
  const { reload, missing } = stalePage(() => true);
  render(<UpdateDialog />);
  act(() => {
    expect(missing('/assets/sealing-old.js')).toBe(false);
  });
  expect(reload).not.toHaveBeenCalled();
  expect(screen.getByRole('dialog', { name: 'New version available' })).toBeVisible();
});

test('typed text is what a composer holds', () => {
  const page = document.createElement('div');
  page.innerHTML = '<div contenteditable="true"><p></p></div><input value="kept">';
  expect(typedText(page)).toBe(false);
  page.querySelector('p')?.append('Half a message');
  expect(typedText(page)).toBe(true);
});

/** A controlled text area of the design system, in a form, as the app's dialogs have one. */
function Instruction() {
  const [text, setText] = useState('');
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
      }}
    >
      <TextArea
        id="instruction"
        label="Instruction"
        value={text}
        onChange={(event) => {
          setText(event.target.value);
        }}
      />
      <button type="submit">Save</button>
    </form>
  );
}

test('with text typed in a controlled text area, a build file that is gone offers the reload', async () => {
  watchTyping();
  const { reload, missing } = stalePage(() => typedText());
  render(
    <>
      <Instruction />
      <UpdateDialog />
    </>,
  );
  await userEvent.type(screen.getByLabelText('Instruction'), 'Keep it short');
  act(() => {
    expect(missing('/assets/drafthelp-old.js')).toBe(false);
  });
  expect(reload).not.toHaveBeenCalled();
  expect(screen.getByRole('dialog', { name: 'New version available' })).toBeVisible();
});

test('a typed field counts until it is empty, also after its form was sent', async () => {
  watchTyping();
  render(<Instruction />);
  const field = screen.getByLabelText('Instruction');
  await userEvent.type(field, 'Keep it short');
  // Whether the save worked is not known yet.
  await userEvent.click(screen.getByRole('button', { name: 'Save' }));
  expect(typedText()).toBe(true);
  await userEvent.clear(field);
  expect(typedText()).toBe(false);
});

test('a checkbox or a slider is no typed text', async () => {
  watchTyping();
  render(
    <>
      <input type="checkbox" aria-label="Pinned" />
      <input type="range" aria-label="Volume" />
    </>,
  );
  await userEvent.click(screen.getByLabelText('Pinned'));
  fireEvent.input(screen.getByLabelText('Volume'), { target: { value: '30' } });
  expect(typedText()).toBe(false);
});

test("the fallback's Reload lets a waiting version take over", async () => {
  const next = new FakeWorker('installed');
  act(() => {
    updateStore.set(asWorker(next));
  });
  render(<PartFailure error={new Error('broken')} />);
  await userEvent.click(screen.getByRole('button', { name: 'Reload' }));
  expect(next.postMessage).toHaveBeenCalledWith({ type: updateMessage });
});

test('without a waiting version, Reload asks the server for a newer build and reloads once it took over', async () => {
  const next = new FakeWorker('installing');
  const reg = { installing: null as ServiceWorker | null, waiting: null, update: vi.fn() };
  reg.update.mockImplementation(() => {
    reg.installing = asWorker(next);
    return Promise.resolve();
  });
  const reload = vi.fn();
  const done = reloadLatest(Promise.resolve(reg), reload);
  await vi.waitFor(() => {
    expect(reg.update).toHaveBeenCalledOnce();
  });
  expect(reload).not.toHaveBeenCalled();
  next.move('installed');
  next.move('activating');
  next.move('activated');
  await done;
  expect(reload).toHaveBeenCalledOnce();
});

test('without a newer build, Reload reloads', async () => {
  const update = vi.fn(() => Promise.resolve());
  const reload = vi.fn();
  await reloadLatest(Promise.resolve({ installing: null, waiting: null, update }), reload);
  expect(update).toHaveBeenCalledOnce();
  expect(reload).toHaveBeenCalledOnce();
});
