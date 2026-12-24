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
import { type Document, useDeleteDocument, useRenameDocument } from '../queries';
import { TitleDialog } from '../TitleDialog';

/** What one does with a document as a whole: rename it, as everyone who
 * writes in the conversation may, make it the channel's, as the channel's
 * owners and an admin may, and delete it, as they, its creator and both in a
 * direct conversation may; the server decides either way. */
export function DocumentMenu({ document, channel }: { document: Document; channel: Channel }) {
  const { t } = useTranslation();
  const me = useMe().data;
  const menu = useMenuWithDialog<'rename' | 'delete'>();
  const rename = useRenameDocument(document);
  const set = useSetChannelDocument(document);
  const item = closingItem(menu.close);
  if (channel.mayPost !== true || channel.archived) return null;
  const manages = channel.role === 'owner' || me?.role === 'admin';
  // The channel's document is replaced, not deleted.
  const mayDelete =
    !document.channelDocument &&
    (document.createdBy === me?.id || manages || channel.kind === 'direct');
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
        {item(t('documents.rename'), () => {
          rename.reset();
          menu.setDialog('rename');
        })}
        {manages &&
          hasChannelDocument(channel) &&
          !document.channelDocument &&
          item(t('documents.channel.set'), () => {
            set.mutate();
          })}
        {mayDelete &&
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
      {menu.dialog === 'delete' && <DeleteDialog document={document} onClose={menu.done} />}
    </>
  );
}

function DeleteDialog({ document, onClose }: { document: Document; onClose: () => void }) {
  const { t } = useTranslation();
  const remove = useDeleteDocument(document);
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
