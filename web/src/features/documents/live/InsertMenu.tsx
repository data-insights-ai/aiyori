// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Menu } from '@data-insights-ai/ui';
import type { Editor } from '@tiptap/core';
import { SquarePlus } from 'lucide-react';
import { Fragment, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { PartBoundary } from '../../../ui/PartBoundary';
import { closingItem } from '../../../ui/page/menus';
import { type LiveBlockParams, type LiveBlockPart, slot } from '../../slots';
import { LiveBlock } from '../schema';
import { useLiveBlockKinds } from './queries';
import { useServes } from './useServes';

/** Inserts a live block of a module that is on, once its dialog says what
 * it shows. */
export function InsertMenu({ editor, channelId }: { editor: Editor; channelId: string }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [asking, setAsking] = useState<LiveBlockPart>();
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
    <>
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
              setAsking(b);
            })}
          </Fragment>
        ))}
      </Menu>
      {asking && (
        <PartBoundary>
          <asking.Settings
            channelId={channelId}
            params={undefined}
            onDone={(params) => {
              setAsking(undefined);
              insert(editor, asking.kind, params);
            }}
            onClose={() => {
              setAsking(undefined);
            }}
          />
        </PartBoundary>
      )}
    </>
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
