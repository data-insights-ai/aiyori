// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// One icon means one thing. The bell is Activity, so a muted conversation
// (VolumeX), following a thread (Eye), a reminder (AlarmClock) and do not
// disturb (Moon) each take their own icon, not a bell.
const sources = import.meta.glob<string>(
  ['../**/*.{ts,tsx}', '!../**/*.test.{ts,tsx}', '!../**/*.d.ts'],
  { query: '?raw', import: 'default', eager: true },
);

/** The files that may show a bell: Activity's button and its phone tab. */
const activity = ['../app/phone/PhoneShell.tsx', '../features/notify/inbox/NotificationBell.tsx'];

/** Every import from lucide-react, named or not, from any of its paths. */
const lucideImport = /import\s+([^;]*?)\s+from\s*['"](lucide-react[^'"]*)['"]/g;

/** Whether an import brings a bell: by name, renamed (`Bell as X`), as the
 * whole package (`* as Icons`, which can reach Icons.Bell) or by its own
 * path (`lucide-react/icons/bell`). */
function bringsBell(clause: string, from: string): boolean {
  if (from !== 'lucide-react') return /bell/i.test(from);
  const named = /^\{([^}]*)\}$/.exec(clause.trim());
  if (!named) return true;
  return (named[1] ?? '')
    .split(',')
    .map((name) => name.trim().split(/\s+as\s+/)[0] ?? '')
    .some((name) => /^Bell\w*$/.test(name));
}

test('only Activity shows a bell', () => {
  const bells = Object.entries(sources)
    .filter(([, text]) =>
      [...text.matchAll(lucideImport)].some((m) => bringsBell(m[1] ?? '', m[2] ?? '')),
    )
    .map(([file]) => file)
    .sort();
  expect(bells).toEqual(activity);
});

test('a renamed, whole-package or deep import of a bell counts as a bell', () => {
  expect(bringsBell('{ Bell as Ding }', 'lucide-react')).toBe(true);
  expect(bringsBell('* as Icons', 'lucide-react')).toBe(true);
  expect(bringsBell('Bell', 'lucide-react/icons/bell')).toBe(true);
  expect(bringsBell('{ Moon, VolumeX }', 'lucide-react')).toBe(false);
});
