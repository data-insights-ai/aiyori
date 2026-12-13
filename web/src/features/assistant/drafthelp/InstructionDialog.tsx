// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Dialog, DialogFooter, TextArea } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

/** The longest instruction the API takes. */
const maxInstruction = 1000;

/** Asks for the person's own instruction to their assistant: what to do
 * with the draft, in their words; for the calendar, what to ask it ("do I
 * have time Tuesday afternoon?"). */
export function InstructionDialog({
  calendar = false,
  onClose,
  onAsk,
}: {
  calendar?: boolean;
  onClose: () => void;
  onAsk: (instruction: string) => void;
}) {
  const key = (name: string) => `assistants.draftHelp.${calendar ? 'calendar.' : ''}${name}`;
  const { t } = useTranslation();
  const id = useId();
  const [instruction, setInstruction] = useState('');
  const empty = instruction.trim() === '';
  return (
    <Dialog
      open
      onClose={onClose}
      title={t(key('dialogTitle'))}
      placement="center"
      size="sm"
      closeLabel={t('assistants.draftHelp.cancel')}
      onSubmit={(event) => {
        // React passes the event on through the portal to the composer's
        // form, which would send the draft.
        event.preventDefault();
        event.stopPropagation();
        if (!empty) onAsk(instruction.trim());
      }}
    >
      <TextArea
        id={id}
        label={t(key('instruction'))}
        hint={t(key('instructionHint'))}
        labelTrack="prose"
        value={instruction}
        maxLength={maxInstruction}
        rows={3}
        required
        onChange={(event) => {
          setInstruction(event.target.value);
        }}
      />
      <DialogFooter>
        <Button type="button" variant="ghost" onClick={onClose}>
          {t('assistants.draftHelp.cancel')}
        </Button>
        <Button type="submit" variant="primary" disabled={empty}>
          {t(key('revise'))}
        </Button>
      </DialogFooter>
    </Dialog>
  );
}
