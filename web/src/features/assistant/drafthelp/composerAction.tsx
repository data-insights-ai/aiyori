// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Sparkles } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ToolButton, useToolDone } from '../../../ui/composerTools';
import type { ComposerAction } from '../../slots';
import { useHelpers } from './helpers';
import { WritingHelp } from './WritingHelp';
import './drafthelp.css';

/**
 * Writing with one's agent in the composer: a tool in its "+" that opens
 * the panel under the text (HelpPanel). None for a person without an agent
 * to use. An end-to-end encrypted conversation's composer runs it not at
 * all (ADR 0006).
 */
export const draftHelpAction: ComposerAction = function useDraftHelpAction(context) {
  const { helpers, off } = useHelpers(context.channelId);
  const [open, setOpen] = useState(false);
  const [told, setTold] = useState(false);
  // A new message starts without what was said about the last one.
  const [message, setMessage] = useState(0);
  if (helpers.length === 0) return {};
  return {
    onSent: () => {
      setOpen(false);
      setTold(false);
      setMessage((n) => n + 1);
    },
    buttonOrder: 40,
    button: () => (
      <HelpTool
        off={off}
        onOpen={() => {
          if (off) setTold(true);
          else setOpen(true);
        }}
      />
    ),
    hint: off ? (
      <OffNote told={told} />
    ) : (
      <WritingHelp
        key={message}
        at={context}
        fieldId={context.fieldId}
        helpers={helpers}
        open={open}
        onOpenChange={setOpen}
        revise={context.revise}
      />
    ),
  };
};

/** The tool; where agents are off it is muted, still pressable, to say
 * why under the text, where a screen reader reads it too. */
function HelpTool({ off, onOpen }: { off: boolean; onOpen: () => void }) {
  const { t } = useTranslation();
  const done = useToolDone();
  return (
    <ToolButton
      {...(off ? { className: 'draft-help-off', title: t('agents.draftHelp.off') } : {})}
      label={t('agents.draftHelp.button')}
      icon={<Sparkles aria-hidden />}
      onClick={() => {
        onOpen();
        // The panel takes the focus.
        done(off);
      }}
    />
  );
}

function OffNote({ told }: { told: boolean }) {
  const { t } = useTranslation();
  return told ? (
    <p className="writing-help-status" role="status">
      {t('agents.draftHelp.off')}
    </p>
  ) : null;
}
