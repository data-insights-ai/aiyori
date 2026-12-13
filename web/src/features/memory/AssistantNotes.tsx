// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Dialog,
  DialogFooter,
  EmptyState,
  RecordActions,
  RecordCard,
  Stack,
  TextArea,
} from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../ui/ErrorText';
import { SaveActions } from './SaveFooter';
import { type AssistantNote, useNotes, useSaveNote } from './queries';

/**
 * The person's notes for one of their own assistants: preferences and
 * context it keeps for their own runs. Only they see them, admins
 * included, so the page shows them only on the person's own assistant.
 */
export function AssistantNotes({ assistantId }: { assistantId: string }) {
  const { t } = useTranslation();
  const notes = useNotes(assistantId);
  const remove = useSaveNote(assistantId);
  const [editing, setEditing] = useState<AssistantNote | 'new' | null>(null);
  return (
    <>
      <p>{t('memory.notes.intro')}</p>
      <Button
        variant="secondary"
        size="sm"
        onClick={() => {
          setEditing('new');
        }}
      >
        {t('memory.notes.add')}
      </Button>
      <ErrorText error={notes.error ?? remove.error} />
      {notes.data?.length === 0 && (
        <EmptyState title={t('memory.notes.empty')} body={t('memory.notes.emptyBody')} />
      )}
      {notes.data?.map((n) => (
        <RecordCard key={n.id} layout="row" title={n.text} heading={false}>
          <RecordActions>
            <Button
              variant="ghost"
              size="sm"
              onClick={() => {
                setEditing(n);
              }}
            >
              {t('memory.notes.edit')}
            </Button>
            <Button
              variant="ghost"
              size="sm"
              loading={remove.isPending}
              onClick={() => {
                remove.mutate({ id: n.id, text: null });
              }}
            >
              {t('memory.notes.remove')}
            </Button>
          </RecordActions>
        </RecordCard>
      ))}
      {editing && (
        <NoteDialog
          assistantId={assistantId}
          note={editing === 'new' ? undefined : editing}
          onClose={() => {
            setEditing(null);
          }}
        />
      )}
    </>
  );
}

/** Writes a new note, or changes one. */
function NoteDialog({
  assistantId,
  note,
  onClose,
}: {
  assistantId: string;
  note: AssistantNote | undefined;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const save = useSaveNote(assistantId);
  const [text, setText] = useState(note?.text ?? '');
  return (
    <Dialog
      open
      title={t(note ? 'memory.notes.edit' : 'memory.notes.add')}
      closeLabel={t('memory.dialog.cancel')}
      placement="side"
      size="md"
      onClose={onClose}
      onSubmit={(event) => {
        event.preventDefault();
        save.mutate(
          { ...(note ? { id: note.id } : {}), text: text.trim() },
          { onSuccess: onClose },
        );
      }}
    >
      <Stack variant="form">
        <TextArea
          id={id}
          label={t('memory.notes.text')}
          value={text}
          rows={3}
          maxLength={1000}
          required
          onChange={(event) => {
            setText(event.target.value);
          }}
        />
        <ErrorText error={save.error} />
      </Stack>
      <DialogFooter>
        <SaveActions label={t('memory.dialog.save')} pending={save.isPending} onClose={onClose} />
      </DialogFooter>
    </Dialog>
  );
}
