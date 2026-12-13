// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { ComposerAction } from '../slots';
import { useSendLater } from './SendLater';

/** "Send later…" in the composer's "+", from Send's right-click or long
 * press too, and Schedule while a time is set (useSendLater). */
export const scheduleAction: ComposerAction = useSendLater;
