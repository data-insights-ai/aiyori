// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Menu, MenuItem } from '@data-insights-ai/ui';
import { ChevronDown } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import type { Ask } from './useSuggestion';
import './drafthelp.css';

type Preset = NonNullable<components['schemas']['DraftRevisionRequest']['preset']>;

/** The presets that change a text in its own language, in their order. */
const presets: Exclude<Preset, 'translate' | 'reply'>[] = [
  'improve',
  'fixSpelling',
  'shorter',
  'formal',
  'friendly',
  'markdown',
];

/** The languages a text translates into: the app's own. */
const languages = ['en', 'de', 'es'] as const;

/**
 * What people often ask, one press each: improve the text, fix spelling
 * and grammar, make it shorter, more formal or friendlier, format it as
 * Markdown, translate it; without a text yet, suggest a reply to the
 * conversation. While the agent writes they do nothing but keep the focus.
 */
export function QuickRequests({
  empty,
  busy,
  onAsk,
}: {
  empty: boolean;
  busy: boolean;
  onAsk: (ask: Ask) => void;
}) {
  const { t } = useTranslation();
  const request = (preset: Exclude<Preset, 'translate'>) => (
    <Button
      key={preset}
      type="button"
      size="sm"
      variant="secondary"
      aria-disabled={busy}
      onClick={() => {
        if (!busy) onAsk({ preset });
      }}
    >
      {t(`agents.draftHelp.preset.${preset}`)}
    </Button>
  );
  return (
    <div className="writing-help-quick" role="group" aria-label={t('agents.draftHelp.quick')}>
      {empty ? request('reply') : presets.map(request)}
      {!empty && <Translate busy={busy} onAsk={onAsk} />}
    </div>
  );
}

function Translate({ busy, onAsk }: { busy: boolean; onAsk: (ask: Ask) => void }) {
  const { t, i18n } = useTranslation();
  const [open, setOpen] = useState(false);
  const languageName = new Intl.DisplayNames([i18n.language], { type: 'language' });
  return (
    <Menu
      open={open}
      onOpenChange={(to) => {
        setOpen(to && !busy);
      }}
      label={t('agents.draftHelp.translate')}
      trigger={(props) => (
        <Button {...props} type="button" size="sm" variant="secondary" aria-disabled={busy}>
          {t('agents.draftHelp.translate')}
          <ChevronDown aria-hidden />
        </Button>
      )}
    >
      {languages.map((language) => (
        <MenuItem
          key={language}
          onSelect={() => {
            setOpen(false);
            onAsk({ preset: 'translate', language });
          }}
        >
          {languageName.of(language) ?? language}
        </MenuItem>
      ))}
    </Menu>
  );
}
