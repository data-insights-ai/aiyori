// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Menu, toast } from '@data-insights-ai/ui';
import type { Editor } from '@tiptap/core';
import { NodeSelection, Selection } from '@tiptap/pm/state';
import { SquarePlus } from 'lucide-react';
import { Fragment, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { PartBoundary } from '../../../ui/PartBoundary';
import { closingItem } from '../../../ui/page/menus';
import { type LiveBlockParams, type LiveBlockPart, slot } from '../../slots';
import { roomFor } from '../accepted';
import { LiveBlock } from '../schema';
import { useLiveBlockKinds } from './queries';
import { useServes } from './useServes';

/** Offers the live blocks of the modules that are on; `onInsert` asks what
 * the chosen one shows (InsertDialog). */
export function InsertMenu({
  editor,
  channelId,
  onInsert,
}: {
  editor: Editor;
  channelId: string;
  onInsert: (block: LiveBlockPart) => void;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const kinds = useLiveBlockKinds().data;
  const serves = useServes(channelId);
  const offered = slot('liveBlocks').filter(
    (b) => serves(b) && kinds?.some((k) => k.kind === b.kind && k.on),
  );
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

/** Puts the block where the caret is, after a selected one, and the caret
 * on the line after it: a block that stayed selected would give way to
 * whatever comes next. */
function insert(editor: Editor, kind: string, params: LiveBlockParams) {
  if (!editor.isEditable) return;
  const { selection } = editor.state;
  const at = selection instanceof NodeSelection ? selection.to : selection;
  editor
    .chain()
    .focus()
    .insertContentAt(at, { type: LiveBlock.name, attrs: { kind, params } })
    .command(({ tr }) => {
      const end = tr.selection.to;
      const { nodeAfter, parent } = tr.doc.resolve(end);
      const line = editor.schema.nodes.paragraph;
      // In a text, the rest of it after the block is the line.
      if (line && !parent.isTextblock && (!nodeAfter || nodeAfter.isAtom))
        tr.insert(end, line.create());
      tr.setSelection(Selection.near(tr.doc.resolve(end)));
      return true;
    })
    .run();
}
