// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import type { Level, NotificationSettings, SettingsUpdate } from '..';

export type Weekday = components['schemas']['Weekday'];

/** From when to when, as "09:00". */
interface Hours {
  start: string;
  end: string;
}

export const weekdays: Weekday[] = [
  'monday',
  'tuesday',
  'wednesday',
  'thursday',
  'friday',
  'saturday',
  'sunday',
];

/** The settings form: the API's hours per day, which the form changes for
 * all days at once; hours of a single day, set through the API, stay as
 * they are until then. */
export interface Draft {
  level: Level;
  /** The push level; 'same' follows level. */
  pushLevel: Level | 'same';
  sound: boolean;
  keywords: string;
  timeZone: string;
  scheduled: boolean;
  days: Weekday[];
  /** Every day's hours, chosen or not: one chosen later takes the first's. */
  hours: Record<Weekday, Hours>;
}

export function toDraft(s: NotificationSettings): Draft {
  const { days } = s.schedule;
  const first = days[0] ?? { start: '09:00', end: '17:00' };
  const hoursOf = (day: Weekday): Hours => {
    const { start, end } = days.find((d) => d.day === day) ?? first;
    return { start, end };
  };
  return {
    level: s.level,
    pushLevel: s.pushLevel ?? 'same',
    sound: s.sound,
    keywords: s.keywords.join(', '),
    timeZone: s.timeZone,
    scheduled: s.schedule.enabled,
    days: days.length > 0 ? days.map((d) => d.day) : weekdays.slice(0, 5),
    hours: Object.fromEntries(weekdays.map((w) => [w, hoursOf(w)])) as Record<Weekday, Hours>,
  };
}

const chosen = (d: Draft) => weekdays.filter((w) => d.days.includes(w));

/** The chosen days, those of the same hours together, in the week's order. */
export function spansOf(d: Draft): (Hours & { days: Weekday[] })[] {
  const spans: (Hours & { days: Weekday[] })[] = [];
  for (const day of chosen(d)) {
    const { start, end } = d.hours[day];
    const same = spans.find((s) => s.start === start && s.end === end);
    if (same) same.days.push(day);
    else spans.push({ start, end, days: [day] });
  }
  return spans;
}

/** The hours with every day's start or end changed. */
export function withHours(d: Draft, change: Partial<Hours>): Pick<Draft, 'hours'> {
  return {
    hours: Object.fromEntries(weekdays.map((w) => [w, { ...d.hours[w], ...change }])) as Record<
      Weekday,
      Hours
    >,
  };
}

export function toUpdate(d: Draft): SettingsUpdate {
  return {
    level: d.level,
    ...(d.pushLevel === 'same' ? {} : { pushLevel: d.pushLevel }),
    sound: d.sound,
    keywords: d.keywords
      .split(',')
      .map((k) => k.trim())
      .filter(Boolean),
    timeZone: d.timeZone,
    schedule: {
      enabled: d.scheduled,
      days: chosen(d).map((day) => ({ day, ...d.hours[day] })),
    },
  };
}

/** The time zones the browser knows, the person's own first. */
export function timeZones(current: string): string[] {
  const all = Intl.supportedValuesOf('timeZone');
  return all.includes(current) ? all : [current, ...all];
}

/** The props of a part of the settings form. */
export interface DraftFields {
  draft: Draft;
  onChange: (change: Partial<Draft>) => void;
}
