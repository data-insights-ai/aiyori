// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  alertOptions,
  cacheName,
  closeAlerts,
  closeRead,
  onlyCloses,
  readPages,
  pushAlert,
  route,
  staleCaches,
  type RequestFacts,
} from './rules';

const origin = 'https://aiyori.test';
const precached = new Set(['/index.html', '/assets/index-abc123.js', '/icons/icon-192.png']);

function get(path: string, mode: RequestMode = 'no-cors', method = 'GET'): RequestFacts {
  return { url: new URL(path, origin).href, method, mode };
}

test('pages of the app get the cached shell', () => {
  for (const path of ['/', '/channels/0193a5d0', '/settings/notifications?x=1', '/sign-in']) {
    expect(route(get(path, 'navigate'), origin, precached)).toBe('shell');
  }
});

test('the build files are taken from the cache', () => {
  expect(route(get('/assets/index-abc123.js'), origin, precached)).toBe('cache');
  // A file of the previous build, which an open page of it still loads.
  expect(route(get('/assets/other-def456.js'), origin, precached)).toBe('cache');
  expect(route(get('/icons/icon-192.png'), origin, precached)).toBe('cache');
  // The manifest and iOS's icon carry the workspace's name and logo from
  // the server (vite/appShell.ts leaves them out of the precache).
  for (const path of ['/manifest.webmanifest', '/icons/apple-touch-icon.png'])
    expect(route(get(path), origin, precached)).toBe('network');
});

test('the API, realtime, uploads and anything personal never touch the cache', () => {
  for (const path of [
    '/api/v1/me',
    '/api/v1/realtime/connection',
    '/api/v1/channels/1/attachments',
    '/api/v1/files/1',
    '/api/v1/me/avatar',
    '/api/v1/workspace/logo',
  ]) {
    expect(route(get(path), origin, precached)).toBe('network');
    expect(route(get(path, 'navigate'), origin, precached)).toBe('network');
  }
});

test('what is not of the build goes to the network', () => {
  // Writes, other origins, the documentation site, files the browser
  // opens, a build file with a query, files not in the list.
  expect(route(get('/assets/index-abc123.js', 'cors', 'POST'), origin, precached)).toBe('network');
  expect(route(get('https://push.example.org/x'), origin, precached)).toBe('network');
  expect(route(get('/docs/', 'navigate'), origin, precached)).toBe('network');
  expect(route(get('/docs', 'navigate'), origin, precached)).toBe('network');
  expect(route(get('/llms.txt', 'navigate'), origin, precached)).toBe('network');
  expect(route(get('/assets/index-abc123.js?v=2'), origin, precached)).toBe('network');
  expect(route(get('/sw.js'), origin, precached)).toBe('network');
});

test('activate keeps the current version cache and the one made before it', () => {
  const current = cacheName('v3');
  expect(staleCaches([cacheName('v1'), cacheName('v2'), current], current)).toEqual([
    cacheName('v1'),
  ]);
  expect(staleCaches([cacheName('v2'), current], current)).toEqual([]);
  expect(staleCaches([current], current)).toEqual([]);
});

test('a push shows its title, line and a page of this origin only', () => {
  expect(pushAlert({ title: 'Bob', body: 'in #general', tag: 't', url: '/channels/1' })).toEqual({
    title: 'Bob',
    body: 'in #general',
    tag: 't',
    url: '/channels/1',
  });
  expect(pushAlert({ url: '//evil.example/x' }).url).toBe('/');
  expect(pushAlert({ url: 'https://evil.example/' }).url).toBe('/');
  // The browser reads a backslash as a slash and drops tabs and newlines.
  for (const url of [
    '/\\evil.example',
    '/\t/evil.example',
    '/\n\\evil.example',
    '\\\\evil.example',
  ])
    expect(pushAlert({ url }).url, JSON.stringify(url)).toBe('/');
  expect(pushAlert({ url: '/messages/1?thread=2' }).url).toBe('/messages/1?thread=2');
  expect(pushAlert(null)).toEqual({ title: 'Aiyori', body: '', tag: undefined, url: '/' });
});

test('a tagged notification alerts again when it replaces one of its conversation', () => {
  const alert = pushAlert({
    title: 'Aiyori',
    body: 'New message in #general',
    tag: 'c1',
    url: '/channels/c1',
  });
  expect(alertOptions(alert)).toEqual({
    body: 'New message in #general',
    data: { url: '/channels/c1' },
    tag: 'c1',
    renotify: true,
  });
  expect(alertOptions(pushAlert({ title: 'Aiyori' }))).toEqual({ body: '', data: { url: '/' } });
  expect(alertOptions({ body: 'b', tag: 'aiyori', silent: true })).toEqual({
    body: 'b',
    tag: 'aiyori',
    renotify: true,
    silent: true,
  });
});

test('reading a conversation closes its alerts in this browser: the main view its own, a thread its own', async () => {
  const closed: string[] = [];
  const shown = (name: string, tag: string, thread?: string) => ({
    tag,
    data: alertOptions(pushAlert({ tag, url: '/messages/m', thread })).data as unknown,
    close: () => {
      closed.push(name);
    },
  });
  const all = [
    shown('main of c1', 'c1'),
    shown('thread t1 of c1', 'c1', 't1'),
    shown('main of c2', 'c2'),
  ];
  const registration = {
    getNotifications: ({ tag }: { tag: string }) =>
      Promise.resolve(all.filter((n) => n.tag === tag)),
  };
  await closeAlerts(registration, 'c1');
  expect(closed).toEqual(['main of c1']);
  await closeAlerts(registration, 'c1', 't1');
  expect(closed).toEqual(['main of c1', 'thread t1 of c1']);
});

test('a push closes the alerts of the pages read elsewhere, and no newer one', async () => {
  const closed: string[] = [];
  const shown = (url: string) => ({ data: { url }, close: () => closed.push(url) });
  const all = [shown('/messages/read'), shown('/messages/newer'), { data: null, close: vi.fn() }];
  const getNotifications = vi.fn(() => Promise.resolve(all));
  await closeRead({ getNotifications }, readPages({ read: ['/messages/read', '/messages/gone'] }));
  expect(closed).toEqual(['/messages/read']);
  getNotifications.mockClear();
  await closeRead({ getNotifications }, readPages({ title: 'Ben' }));
  expect(getNotifications).not.toHaveBeenCalled();
});

test('only a push without a title that names read pages shows nothing', () => {
  expect(onlyCloses({ read: ['/messages/a'] })).toBe(true);
  expect(onlyCloses({ title: 'Ben', read: ['/messages/a'] })).toBe(false);
  // Whatever else comes shows an alert: a browser may end a site's push
  // that shows nothing.
  for (const data of [null, {}, { read: [] }, { read: 'x' }, { read: ['//evil.example'] }])
    expect(onlyCloses(data)).toBe(false);
});
