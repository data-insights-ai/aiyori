// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import type { Level, NotificationSettings, SettingsUpdate } from '..';

export type Weekday = components['schemas']['Weekday'];

export const weekdays: Weekday[] = [
  'monday',
  'tuesday',
  'wednesday',
  'thursday',
  'friday',
  'saturday',
  'sunday',
];

/** The settings form: the API's per-day hours, edited as one span for
 * the chosen days. */
export interface Draft {
  level: Level;
  /** The push level; 'same' follows level. */
  pushLevel: Level | 'same';
  sound: boolean;
  keywords: string;
  timeZone: string;
  scheduled: boolean;
  days: Weekday[];
  start: string;
  end: string;
}

export function toDraft(s: NotificationSettings): Draft {
  const first = s.schedule.days[0];
  return {
    level: s.level,
    pushLevel: s.pushLevel ?? 'same',
    sound: s.sound,
    keywords: s.keywords.join(', '),
    timeZone: s.timeZone,
    scheduled: s.schedule.enabled,
    days: s.schedule.days.length > 0 ? s.schedule.days.map((d) => d.day) : weekdays.slice(0, 5),
    start: first?.start ?? '09:00',
    end: first?.end ?? '17:00',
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
      days: weekdays
        .filter((w) => d.days.includes(w))
        .map((day) => ({ day, start: d.start, end: d.end })),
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
