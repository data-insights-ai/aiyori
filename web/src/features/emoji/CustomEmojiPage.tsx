// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Entry,
  EntryEnd,
  EntryList,
  FileField,
  Stack,
  TextField,
} from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { Collection, useCreating } from '../../ui/lists/collection';
import { FormDialog } from '../../ui/page/dialogs';
import { useMe } from '../identity';
import { ErrorText } from '../../ui/ErrorText';
import {
  type CustomEmoji,
  maxEmojiBytes,
  useAddCustomEmoji,
  useCustomEmoji,
  useDeleteCustomEmoji,
} from './customEmoji';
import { CustomEmojiImage } from './CustomEmojiImage';
import { useNames } from '../people/directory';

/** /settings/emoji: the workspace's custom emoji, for everyone signed in.
 * Whoever the workspace's emojiCreation allows adds one in a side
 * dialog; whoever added one and admins delete it.
 * Messages and reactions write it `:name:`. */
export function CustomEmojiPage() {
  const { t } = useTranslation();
  const list = useCustomEmoji();
  const creating = useCreating();
  const canAdd = list.data?.canAdd === true;
  return (
    <Stack gap={16}>
      {list.data && !canAdd && <p className="hint">{t('emojiAdmin.adminsOnly')}</p>}
      <Collection
        error={<ErrorText error={list.error} />}
        title={t('emojiAdmin.title')}
        note={t('emojiAdmin.intro')}
        newLabel={t('emojiAdmin.new')}
        onNew={canAdd ? creating.start : undefined}
        pending={list.isPending}
        empty={
          list.data?.items.length === 0 && {
            title: t('emojiAdmin.none'),
            body: t('emojiAdmin.noneBody'),
          }
        }
      >
        {list.data && list.data.items.length > 0 && <EmojiList items={list.data.items} />}
      </Collection>
      {creating.opened && <AddEmoji onClose={creating.close} />}
    </Stack>
  );
}

function AddEmoji({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation();
  const id = useId();
  const [name, setName] = useState('');
  const [file, setFile] = useState<File | undefined>();
  const add = useAddCustomEmoji();
  return (
    <FormDialog
      eyebrow={t('emojiAdmin.title')}
      title={t('emojiAdmin.new')}
      submitLabel={t('emojiAdmin.add')}
      pending={add.isPending}
      canSubmit={file !== undefined}
      onSubmit={() => {
        if (file) add.mutate({ name: name.trim(), file }, { onSuccess: onClose });
      }}
      onClose={onClose}
    >
      <TextField
        id={`${id}-name`}
        label={t('emojiAdmin.name')}
        hint={t('emojiAdmin.nameHint')}
        value={name}
        required
        pattern="[a-z0-9_\-]{2,32}"
        maxLength={32}
        mono
        onChange={(event) => {
          setName(event.target.value.toLowerCase());
        }}
      />
      <FileField
        id={`${id}-file`}
        label={t('emojiAdmin.file')}
        hint={t('emojiAdmin.fileHint')}
        file={file}
        accept="image/png,image/gif,image/webp"
        maxBytes={maxEmojiBytes}
        dropLabel={t('emojiAdmin.drop')}
        chooseLabel={t('emojiAdmin.choose')}
        emptyLabel={t('emojiAdmin.empty')}
        clearLabel={t('emojiAdmin.clear')}
        wrongTypeLabel={t('emojiAdmin.wrongType')}
        tooLargeLabel={t('emojiAdmin.tooLarge')}
        onFileChange={setFile}
      />
      <ErrorText error={add.error} invalid={t('emojiAdmin.invalid')} />
    </FormDialog>
  );
}

/** Every custom emoji with who added it; the delete button for whoever
 * added it and for admins. */
function EmojiList({ items }: { items: CustomEmoji[] }) {
  const { t } = useTranslation();
  const me = useMe().data;
  const name = useNames();
  const remove = useDeleteCustomEmoji();
  return (
    <>
      <EntryList label={t('emojiAdmin.title')}>
        {items.map((e) => (
          <Entry key={e.id}>
            <span className="emoji-table">
              <CustomEmojiImage emoji={e} decorative />
            </span>
            <span>
              <code>{`:${e.name}:`}</code> {t('emojiAdmin.addedBy', { name: name(e.createdBy) })}
            </span>
            {(me?.role === 'admin' || me?.id === e.createdBy) && (
              <EntryEnd>
                <Button
                  variant="secondary"
                  size="sm"
                  aria-label={t('emojiAdmin.delete', { name: `:${e.name}:` })}
                  disabled={remove.isPending}
                  onClick={() => {
                    remove.mutate(e.name);
                  }}
                >
                  {t('ui.delete')}
                </Button>
              </EntryEnd>
            )}
          </Entry>
        ))}
      </EntryList>
      <ErrorText error={remove.error} />
    </>
  );
}
