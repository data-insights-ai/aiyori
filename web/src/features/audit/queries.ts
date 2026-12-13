// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useInfiniteQuery, useMutation } from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import { useTimeZone } from '../people';
import { atDayTime, endOfDay } from '../../ui/when';
import { auditActionValues, type components } from '../../api/schema.gen';

export type AuditEvent = components['schemas']['AuditEvent'];
type AuditAction = components['schemas']['AuditAction'];

/** The log's query keys: every page of every filter is under `events`. */
export const auditKeys = { events: ['audit', 'events'] as const };

/** Every action of the contract's AuditAction, for the filter. */
export const auditActions = auditActionValues;

/** The filters of the page; empty strings match everything, dates are days. */
export type AuditFilter = { actor: string; action: string; since: string; until: string };

/** The filter as query parameters: whole days in the person's time zone. */
function query(f: AuditFilter, zone: string) {
  const since = atDayTime(f.since, 0, 0, zone)?.toISOString();
  const until = endOfDay(f.until, zone)?.toISOString();
  return {
    ...(f.actor ? { actor: f.actor } : {}),
    ...(f.action ? { action: f.action as AuditAction } : {}),
    ...(since ? { since } : {}),
    ...(until ? { until } : {}),
  };
}

export function useAuditEvents(filter: AuditFilter) {
  // The days' instants depend on the zone, so the key holds the parameters.
  const params = query(filter, useTimeZone());
  return useInfiniteQuery({
    queryKey: [...auditKeys.events, params] as const,
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam }) => {
      const { data, error, response } = await api.GET('/audit-events', {
        params: {
          query: { ...params, limit: 50, ...(pageParam ? { cursor: pageParam } : {}) },
        },
      });
      if (error) fail(error, response);
      return data;
    },
    getNextPageParam: (page) => page.nextCursor,
  });
}

/** Downloads every entry the filter matches as a file. */
export function useAuditExport(filter: AuditFilter) {
  const zone = useTimeZone();
  return useMutation({
    mutationFn: async (format: 'csv' | 'json') => {
      const { data, error, response } = await api.GET('/audit-events/export', {
        params: { query: { ...query(filter, zone), format } },
        parseAs: 'blob',
      });
      if (error) fail(error, response);
      const url = URL.createObjectURL(data);
      const link = document.createElement('a');
      link.href = url;
      link.download = `audit.${format}`;
      link.click();
      // The download starts after this task; revoking at once can cancel it.
      setTimeout(() => {
        URL.revokeObjectURL(url);
      }, 0);
    },
  });
}
