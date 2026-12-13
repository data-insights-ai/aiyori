// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { integrationKeys } from '../integrations';
import { gifKeys } from './queries';

/** GIF search on or off; the composer offers /gif only while it is on, so
 * the commands refetch too. Undefined for other events. */
export const gifEventKeys = (event: RealtimeEvent): QueryKey[] | undefined =>
  event.type === 'gifs.changed' ? [gifKeys.settings, integrationKeys.allCommands] : undefined;
