// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { templateKeys } from './queries';

/** An applied template of the person, or for an admin one without
 * owner, changed (appliedId): the list and each one refetch, since the
 * key of one is below the list's. Undefined for other events. */
export const templateEventKeys = (event: RealtimeEvent): QueryKey[] | undefined =>
  event.type === 'applied-assistant-template.changed' ? [templateKeys.applied] : undefined;
