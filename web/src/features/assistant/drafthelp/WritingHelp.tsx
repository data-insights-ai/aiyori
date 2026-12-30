// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { Assistant } from '..';
import { HelpPanel } from './HelpPanel';
import type { Writing } from './useSuggestion';
import './drafthelp.css';

/** Under a text while the person writes with their agent: the panel, then
 * that a suggestion took the text's place, with Undo. */
export function WritingHelp({
  at,
  fieldId,
  helpers,
  open,
  onOpenChange,
  revise,
}: {
  at: Writing;
  /** The text's field, which gets the focus back. */
  fieldId: string;
  helpers: readonly Assistant[];
  open: boolean;
  onOpenChange: (open: boolean) => void;
  revise: (text: string) => void;
}) {
  const { t } = useTranslation();
  const [used, setUsed] = useState<{ name: string; before: string }>();
  if (open)
    return (
      <HelpPanel
        at={at}
        helpers={helpers}
        onUse={(text, name) => {
          setUsed({ name, before: at.text });
          revise(text);
          onOpenChange(false);
        }}
        onClose={() => {
          setUsed(undefined);
          onOpenChange(false);
          document.getElementById(fieldId)?.focus();
        }}
      />
    );
  if (used === undefined) return null;
  return (
    <p className="writing-help-used" role="status">
      {t('agents.draftHelp.used', { name: used.name })}{' '}
      <Button
        type="button"
        variant="ghost"
        size="sm"
        onClick={() => {
          revise(used.before);
          setUsed(undefined);
        }}
      >
        {t('agents.draftHelp.undo')}
      </Button>
    </p>
  );
}
