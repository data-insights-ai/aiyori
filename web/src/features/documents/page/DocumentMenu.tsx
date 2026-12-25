// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, ConfirmDialog, Menu } from '@data-insights-ai/ui';
import { useNavigate } from '@tanstack/react-router';
import { Ellipsis } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { ProblemError } from '../../../api/problem';
import { failedChange } from '../../../ui/ErrorText';
import { closingItem, useMenuWithDialog } from '../../../ui/page/menus';
import type { Channel } from '../../chat';
import { useMe } from '../../identity';
import { hasChannelDocument, useSetChannelDocument } from '../channel';
import { type OpenDocument, useSealedChange } from '../encrypted';
import { type Document, isSealed, useDeleteDocument, useRenameDocument } from '../queries';
import { TitleDialog } from '../TitleDialog';

type Me = ReturnType<typeof useMe>['data'];

const manages = (channel: Channel, me: Me) => channel.role === 'owner' || me?.role === 'admin';

/** The channel's document is replaced, not deleted. */
const mayDelete = (document: Document, channel: Channel, me: Me) =>
  !document.channelDocument &&
  (manages(channel, me) || channel.kind === 'direct' || document.createdBy === me?.id);

/** What one does with a document as a whole: rename it, as everyone who
 * writes in the conversation may, make it the channel's, as the channel's
 * owners and an admin may, and delete it, as they, its creator and both in a
 * direct conversation may, also where nobody writes any more; the server
 * decides either way. */
export function DocumentMenu({
  document,
  channel,
  open,
}: {
  document: Document;
  channel: Channel;
  /** A sealed one as this device has it. */
  open: OpenDocument | undefined;
}) {
  const { t } = useTranslation();
  const me = useMe().data;
  const menu = useMenuWithDialog<'rename' | 'delete'>();
  const plain = useRenameDocument(document);
  const sealed = useSealedChange(async (title: string) => open?.text.rename(title));
  const rename = isSealed(document) ? sealed : plain;
  const set = useSetChannelDocument(document);
  const item = closingItem(menu.close);
  const writes = channel.mayPost === true && !channel.archived;
  const deletes = mayDelete(document, channel, me);
  if (!writes && !deletes) return null;
  return (
    <>
      <Menu
        open={menu.open}
        onOpenChange={menu.setOpen}
        label={t('documents.menu')}
        align="end"
        trigger={(props) => (
          <Button
            {...props}
            variant="ghost"
            size="sm"
            iconOnly
            aria-label={t('documents.menu')}
            title={t('documents.menu')}
          >
            <Ellipsis aria-hidden />
          </Button>
        )}
      >
        {writes &&
          item(t('documents.rename'), () => {
            rename.reset();
            menu.setDialog('rename');
          })}
        {writes &&
          manages(channel, me) &&
          hasChannelDocument(channel) &&
          !document.channelDocument &&
          item(t('documents.channel.set'), () => {
            set.mutate();
          })}
        {deletes &&
          item(
            t('documents.delete'),
            () => {
              menu.setDialog('delete');
            },
            'danger',
          )}
      </Menu>
      {menu.dialog === 'rename' && (
        <TitleDialog
          title={t('documents.rename')}
          submitLabel={t('documents.renameSave')}
          initial={document.title}
          pending={rename.isPending}
          error={rename.error}
          onSubmit={(title) => {
            rename.mutate(title, { onSuccess: menu.done });
          }}
          onClose={menu.done}
        />
      )}
      {menu.dialog === 'delete' && (
        <DeleteDialog document={document} open={open} onClose={menu.done} />
      )}
    </>
  );
}

function DeleteDialog({
  document,
  open,
  onClose,
}: {
  document: Document;
  open: OpenDocument | undefined;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  // Nothing of it stays on this device.
  const remove = useDeleteDocument(document, () => open?.forget());
  const navigate = useNavigate();
  return (
    <ConfirmDialog
      open
      tone="danger"
      title={t('documents.deleteTitle', { title: document.title })}
      confirmLabel={t('documents.delete')}
      cancelLabel={t('ui.cancel')}
      body={t('documents.deleteBody')}
      busy={remove.isPending}
      {...(remove.error instanceof ProblemError && remove.error.status === 409
        ? { error: t('documents.deleteKept') }
        : failedChange(remove.error, t))}
      onClose={onClose}
      onConfirm={() => {
        remove.mutate(undefined, {
          onSuccess: () => {
            void navigate({
              to: '/channels/$channelId',
              params: { channelId: document.channelId },
              replace: true,
            });
          },
        });
      }}
    />
  );
}
