// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { createContext } from 'react';

/**
 * Brings the message being edited into view, from its first line when
 * `long`. The feed around the edit form provides it: its virtualizer owns
 * the scroll position, and a position written to the frame behind its back
 * is moved again when it measures the message (TanStack Virtual holds
 * corrections on iOS and keeps the feed's end). Outside a feed, nothing.
 */
export const EditInView = createContext<(long: boolean) => void>(() => undefined);
