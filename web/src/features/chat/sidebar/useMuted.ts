// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useNotificationSettings } from '../../notify';

/** The ids of the conversations the person muted. */
export function useMuted(): ReadonlySet<string> {
  const settings = useNotificationSettings();
  return new Set(settings.data?.channels.filter((c) => c.muted).map((c) => c.channelId));
}
