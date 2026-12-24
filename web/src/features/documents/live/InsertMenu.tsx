// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Menu, toast } from '@data-insights-ai/ui';
import type { Editor } from '@tiptap/core';
import { SquarePlus } from 'lucide-react';
import { Fragment, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { PartBoundary } from '../../../ui/PartBoundary';
import { closingItem } from '../../../ui/page/menus';
import { type LiveBlockParams, type LiveBlockPart, slot } from '../../slots';
import { roomFor } from '../accepted';
import { LiveBlock } from '../schema';
import { useLiveBlockKinds } from './queries';

/** Offers the live blocks of the modules that are on; `onInsert` asks what
 * the chosen one shows (InsertDialog). */
export function InsertMenu({
  editor,
  onInsert,
}: {
  editor: Editor;
  onInsert: (block: LiveBlockPart) => void;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const kinds = useLiveBlockKinds().data;
  const offered = slot('liveBlocks').filter((b) => kinds?.some((k) => k.kind === b.kind && k.on));
  if (offered.length === 0) return null;
  const item = closingItem(() => {
    setOpen(false);
  });
  return (
    <Menu
      open={open}
      onOpenChange={setOpen}
      label={t('documents.live.insert')}
      trigger={(props) => (
        <Button
          {...props}
          type="button"
          variant="ghost"
          size="sm"
          iconOnly
          tabIndex={-1}
          aria-label={t('documents.live.insert')}
          title={t('documents.live.insert')}
        >
          <SquarePlus aria-hidden />
        </Button>
      )}
    >
      {offered.map((b) => (
        <Fragment key={b.kind}>
          {item(t(b.label), () => {
            if (roomFor(editor.state.doc, b.kind) > 0) onInsert(b);
            else toast({ title: t('documents.live.full', { name: t(b.label) }) });
          })}
        </Fragment>
      ))}
    </Menu>
  );
}

/** Asks what a new live block shows and inserts it. Rendered beside the
 * toolbar, which keeps the mouse and the arrow keys for itself. */
export function InsertDialog({
  block,
  editor,
  channelId,
  onClose,
}: {
  block: LiveBlockPart;
  editor: Editor;
  channelId: string;
  onClose: () => void;
}) {
  return (
    <PartBoundary>
      <block.Settings
        channelId={channelId}
        params={undefined}
        onDone={(params) => {
          onClose();
          insert(editor, block.kind, params);
        }}
        onClose={onClose}
      />
    </PartBoundary>
  );
}

/** Puts the block where the caret is, with a line to write on after it
 * where it would end the document. */
function insert(editor: Editor, kind: string, params: LiveBlockParams) {
  if (!editor.isEditable) return;
  editor
    .chain()
    .focus()
    .insertContent({ type: LiveBlock.name, attrs: { kind, params } })
    .command(({ tr }) => {
      const line = editor.schema.nodes.paragraph;
      if (line && tr.doc.lastChild?.type.name === LiveBlock.name)
        tr.insert(tr.doc.content.size, line.create());
      return true;
    })
    .run();
}
