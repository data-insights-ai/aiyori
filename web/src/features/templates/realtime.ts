// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { templateKeys } from './queries';

/** A template changed (agent-template.changed): the gallery, each
 * template and every preview refetch. An applied template of the person,
 * or for an admin one without owner, changed
 * (applied-agent-template.changed): the list and each one refetch,
 * since the key of one is below the list's, and an update's preview. Undefined for other events. */
export const templateEventKeys = (event: RealtimeEvent): QueryKey[] | undefined => {
  if (event.type === 'agent-template.changed') return [templateKeys.gallery, templateKeys.previews];
  if (event.type === 'applied-agent-template.changed')
    return [templateKeys.applied, templateKeys.previews];
  return undefined;
};
