// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { addDays, dayIn, endOfDay } from '../../../ui/when';

/** How many days a guest's access lasts when the admin names no end, and
 * at most (internal/identity/invitations/guests.go). */
export const defaultGuestDays = 90;
export const maxGuestDays = 365;

/** The day (YYYY-MM-DD) `days` from now in the admin's time zone. */
export function dayFromNow(days: number, zone: string, now = new Date()): string {
  return addDays(dayIn(now, zone), days);
}

/** The end of a day in the admin's time zone as the instant the server
 * takes; undefined for no day. A guest keeps its access through the day it
 * ends on. */
export function guestUntil(day: string, zone: string): string | undefined {
  return endOfDay(day, zone)?.toISOString();
}
