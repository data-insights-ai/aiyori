// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { ComponentType } from 'react';

import { AppearanceSettings } from './appearance';
import { ComposerSettings, ConversationSettings } from './messaging';
import { LanguageSettings } from './region';

/** The preferences tab's sections, in order: each a component that reads
 * and changes its preferences. A feature with settings of a page of its
 * own (notifications) is a tab of the settings instead. */
export const settingsSections: readonly { id: string; Section: ComponentType }[] = [
  { id: 'appearance', Section: AppearanceSettings },
  { id: 'language', Section: LanguageSettings },
  { id: 'composer', Section: ComposerSettings },
  { id: 'conversations', Section: ConversationSettings },
];
