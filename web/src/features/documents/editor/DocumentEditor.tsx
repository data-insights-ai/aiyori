// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { ConfirmDialog } from '@data-insights-ai/ui';
import { useQueryClient } from '@tanstack/react-query';
import type { Editor } from '@tiptap/core';
import { EditorContent, useEditorState } from '@tiptap/react';
import { type CSSProperties, type ReactNode, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useNames } from '../../people/directory';
import { meQuery, useMe } from '../../identity';
import { AskedLink, useLinkForm } from '../../chat/composer/format';
import {
  type CompletionList,
  OptionList,
  useListAttributes,
  useMentionList,
  useMentionNames,
} from '../../chat/composer/completion';
import type { LiveBlockPart } from '../../slots';
import { safeHref } from '../accepted';
import { EditsInText } from '../automation';
import { askComment, CommentDialog, useCommentMarks } from '../comments';
import { type OpenDocument, type OpenState, sealedText } from '../encrypted';
import { InsertDialog } from '../live';
import type { Document, DocumentWithText } from '../queries';
import { peopleIn, type Shelf } from '../together';
import { useFoundBlock } from './found';
import { DocumentToolbar } from './Toolbar';
import { Ended, Standing } from './Standing';
import { useDocumentEditor } from './useDocumentEditor';
import './document.css';

interface Props {
  document: Document & Pick<DocumentWithText, 'content'>;
  /** A sealed one as this device has it open. */
  opened?: { open: OpenDocument; state: OpenState };
  /** Its title now; the text is read once. */
  title: string;
  shelf: Shelf;
  editable: boolean;
  /** Drops what is unsent and reads the stored text. */
  onStartAgain: () => void;
  /** The comment the reader looks at, by its message. */
  comment: string | undefined;
  /** The block a search result leads to, by its place among them. */
  block: number | undefined;
  /** Opens a comment. */
  onComment: (messageId: string) => void;
  head: (people: ReactNode, standing: ReactNode) => ReactNode;
}

/**
 * A document's text with its tools, written together with everyone who has
 * it open: their edits and cursors show as they happen. `head` places what
 * the page's head shows of it: who else is there and whether everything is
 * saved.
 */
export function DocumentEditor({
  document,
  opened,
  title,
  shelf,
  editable,
  onStartAgain,
  comment,
  block,
  onComment,
  head,
}: Props) {
  const id = useId();
  const nameOf = useNames();
  const mentionName = useMentionNames();
  const me = useMe().data?.id ?? '';
  const client = useQueryClient();
  const link = useLinkForm();
  const open = opened?.open;
  const [sealed] = useState(() => open && sealedText(open, me));
  const keys: { list?: CompletionList } = {};
  const {
    editor,
    standing,
    caret,
    editable: writes,
    leaving,
    asNew,
  } = useDocumentEditor({
    document,
    sealed,
    shelf,
    me,
    editable,
    title,
    nameOf: (mentioned) => mentionName(mentioned) ?? nameOf(mentioned),
    onKey: (event) => keys.list?.open === true && keys.list.key(event),
    onLink: link.ask,
    onComment,
    signedIn: () => client.getQueryData(meQuery.queryKey)?.id,
  });
  const list = useMentionList({ id, channelId: document.channelId, caret });
  keys.list = list;
  useListAttributes(editor, list);
  useCommentMarks(editor, { document, opened }, comment);
  return (
    <>
      {head(<People editor={editor} nameOf={nameOf} />, <Standing standing={standing} />)}
      <Ended standing={standing} editor={editor} onStartAgain={onStartAgain} asNew={asNew} />
      <Tools
        editor={editor}
        document={document}
        open={open}
        writes={writes}
        link={link}
        onComment={onComment}
      />
      <div className="document-scroll">
        <EditorContent editor={editor} className="document-page" />
        {/* Automation neither reads nor writes a sealed one. */}
        {!open && (
          <EditsInText
            editor={editor}
            documentId={document.id}
            channelId={document.channelId}
            writes={writes}
          />
        )}
      </div>
      <Leaving leaving={leaving} />
      {list.open && <OptionList list={list} style={atCaret(editor)} />}
      <span className="sr-only" role="status">
        {list.open ? list.count : ''}
      </span>
      <Found editor={editor} block={block} />
    </>
  );
}

/** Leads to the block a search result names and says so. */
function Found({ editor, block }: { editor: Editor; block: number | undefined }) {
  const { t } = useTranslation();
  const found = useFoundBlock(editor, block);
  return (
    <span className="sr-only" role="status">
      {found ? t('documents.found') : ''}
    </span>
  );
}

/** The tools above the text, and what they ask for: a link's address, a
 * comment's text, what a live block shows. Their dialogs lie beside the
 * toolbar, which would take the arrow keys and the mouse in them. */
function Tools({
  editor,
  document,
  open,
  writes,
  link,
  onComment,
}: {
  editor: Editor;
  document: Document;
  open: OpenDocument | undefined;
  writes: boolean;
  link: ReturnType<typeof useLinkForm>;
  onComment: (messageId: string) => void;
}) {
  const [commenting, setCommenting] = useState(false);
  const [inserting, setInserting] = useState<LiveBlockPart>();
  const ask = (on: boolean) => {
    editor.view.dispatch(askComment(editor.state, on));
    setCommenting(on);
  };
  if (!writes) return null;
  return (
    <>
      <DocumentToolbar
        editor={editor}
        channelId={document.channelId}
        onInsert={setInserting}
        onLink={link.ask}
        onComment={() => {
          ask(true);
        }}
      />
      {link.address !== undefined && (
        <div className="document-link">
          <AskedLink editor={editor} link={link} allowed={safeHref} />
        </div>
      )}
      {inserting && (
        <InsertDialog
          block={inserting}
          editor={editor}
          channelId={document.channelId}
          onClose={() => {
            setInserting(undefined);
          }}
        />
      )}
      {commenting && (
        <CommentDialog
          editor={editor}
          document={document}
          open={open}
          onDone={(messageId) => {
            ask(false);
            onComment(messageId);
          }}
          onClose={() => {
            ask(false);
          }}
        />
      )}
    </>
  );
}

/** Asks before edits are lost that are neither sent nor kept here. */
function Leaving({ leaving }: { leaving: ReturnType<typeof useDocumentEditor>['leaving'] }) {
  const { t } = useTranslation();
  if (leaving.status !== 'blocked') return null;
  return (
    <ConfirmDialog
      open
      tone="danger"
      cancelLabel={t('ui.cancel')}
      title={t('documents.leaving.title')}
      body={t('documents.leaving.body')}
      confirmLabel={t('documents.leaving.leave')}
      onConfirm={leaving.proceed}
      onClose={leaving.reset}
    />
  );
}

/** Under the caret, or above it in the lower half of the window. */
function atCaret(editor: Editor): CSSProperties {
  const { left, top, bottom } = editor.view.coordsAtPos(editor.state.selection.head);
  const below = bottom < window.innerHeight / 2;
  return {
    position: 'fixed',
    inset: 'auto',
    left: Math.max(8, Math.min(left, window.innerWidth - 328)),
    inlineSize: 320,
    ...(below ? { top: bottom } : { bottom: window.innerHeight - top }),
  };
}

/** Who else is in the document, named; colours tell their cursors apart. */
function People({ editor, nameOf }: { editor: Editor; nameOf: (id: string) => string }) {
  const { t } = useTranslation();
  const people = useEditorState({ editor, selector: ({ editor: e }) => peopleIn(e.state).join() });
  const ids = people === '' ? [] : people.split(',');
  const names = ids.map(nameOf).join(', ');
  return (
    <span className="document-people" role="status">
      {ids.length > 0 && t('documents.alsoHere', { names })}
    </span>
  );
}
