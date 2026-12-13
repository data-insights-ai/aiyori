// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { fromFields, parseRemind, remindPresets, sendPresets, toFields } from './when';
import { addDays, atDayTime, atWallClock, endOfDay, sameDay, wallClock } from './zone';

// Times read in the person's zone, whatever the device's: Vienna here.
const vienna = 'Europe/Vienna';
const at = (iso: string) => new Date(iso);
// Friday, 27 November 2026, 16:40 in Vienna (UTC+1).
const friday = at('2026-11-27T15:40:00Z');

test('send-later presets fall in the zone’s day', () => {
  const [soon, tomorrow, monday] = sendPresets(friday, vienna);
  expect(soon?.at).toEqual(at('2026-11-27T16:10:00Z'));
  expect(tomorrow?.at).toEqual(at('2026-11-28T08:00:00Z'));
  expect(monday?.at).toEqual(at('2026-11-30T08:00:00Z'));
  // On a Monday morning "Monday" is a week ahead.
  expect(sendPresets(at('2026-11-30T07:00:00Z'), vienna)[2]?.at).toEqual(
    at('2026-12-07T08:00:00Z'),
  );
  // Late Friday in New York is Saturday in Vienna: "tomorrow" is Sunday there.
  expect(sendPresets(at('2026-11-28T03:00:00Z'), vienna)[1]?.at).toEqual(
    at('2026-11-29T08:00:00Z'),
  );
});

test('reminder presets', () => {
  expect(remindPresets(friday, vienna).map((p) => p.at.getTime() - friday.getTime())).toEqual([
    30 * 60_000,
    60 * 60_000,
    120 * 60_000,
    at('2026-11-28T08:00:00Z').getTime() - friday.getTime(),
  ]);
});

test('9:00 tomorrow stays 9:00 across a change of daylight saving time', () => {
  // Saturday 28 March 2026 in Vienna; the clocks go forward that night.
  const tomorrow = remindPresets(at('2026-03-28T12:00:00Z'), vienna).at(-1);
  expect(tomorrow?.at).toEqual(at('2026-03-29T07:00:00Z'));
  expect(wallClock(at('2026-03-29T07:00:00Z'), vienna)).toMatchObject({ hour: 9, day: 29 });
  expect(atWallClock({ year: 2026, month: 10, day: 25, hour: 9, minute: 0 }, vienna)).toEqual(
    at('2026-10-25T08:00:00Z'),
  );
});

test('fields round-trip a time in the zone, and days compare there', () => {
  expect(toFields(friday, vienna)).toEqual({ day: '2026-11-27', time: '16:40' });
  expect(fromFields('2026-11-27', '16:40', vienna)).toEqual(friday);
  expect(fromFields('2026-11-27', '', vienna)).toBeUndefined();
  expect(toFields(friday, 'America/New_York')).toEqual({ day: '2026-11-27', time: '10:40' });
  // 23:30 UTC is the same day in New York, the next in Vienna.
  expect(sameDay(at('2026-11-27T12:00:00Z'), at('2026-11-27T23:30:00Z'), 'America/New_York')).toBe(
    true,
  );
  expect(sameDay(at('2026-11-27T12:00:00Z'), at('2026-11-27T23:30:00Z'), vienna)).toBe(false);
});

test('reads the arguments of /remind', () => {
  expect(parseRemind('me to call Bob at 17:30', friday, vienna)).toEqual({
    text: 'call Bob',
    at: at('2026-11-27T16:30:00Z'),
  });
  expect(parseRemind('me stand-up at 9', friday, vienna)?.at).toEqual(at('2026-11-28T08:00:00Z'));
  expect(parseRemind('me tea in 20 min', friday, vienna)?.at).toEqual(at('2026-11-27T16:00:00Z'));
  expect(parseRemind('me review in 2 hours', friday, vienna)?.at).toEqual(
    at('2026-11-27T17:40:00Z'),
  );
  expect(parseRemind('me invoices tomorrow', friday, vienna)).toEqual({
    text: 'invoices',
    at: at('2026-11-28T08:00:00Z'),
  });
  expect(parseRemind('me something', friday, vienna)).toBeUndefined();
  expect(parseRemind('me x at 25:00', friday, vienna)).toBeUndefined();
  expect(parseRemind('hello', friday, vienna)).toBeUndefined();
});

test('/remind reads no more than a reminder holds', () => {
  const long = `me ${'x'.repeat(1000)} at 17:30`;
  expect(parseRemind(long, friday, vienna)).toBeUndefined();
});

test('a day ends at its last second in the zone; no day has no end', () => {
  expect(endOfDay('2026-11-27', vienna)).toEqual(at('2026-11-27T22:59:59Z'));
  expect(endOfDay('', vienna)).toBeUndefined();
  expect(addDays('2026-12-31', 1)).toBe('2027-01-01');
  expect(atDayTime('2026-11-27', 0, 0, vienna)).toEqual(at('2026-11-26T23:00:00Z'));
  expect(atDayTime('', 0, 0, vienna)).toBeUndefined();
});
