// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import {
  type NodeViewProps,
  NodeViewWrapper,
  ReactNodeViewRenderer,
  useEditorState,
} from '@tiptap/react';
import { Settings2, Trash2 } from 'lucide-react';
import { type ReactNode, useState } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';

import { PartBoundary } from '../../../ui/PartBoundary';
import { type LiveBlockData, type LiveBlockParams, type LiveBlockPart, slot } from '../../slots';
import { LiveBlock } from '../schema';
import { useLiveBlockKinds } from './queries';
import { useServes } from './useServes';
import { useSeen } from './useSeen';
import './live.css';

/** The document's live block with its module's data, in a document of the
 * conversation. */
export const shownLiveBlock = (channelId: string) =>
  LiveBlock.extend<{ channelId: string }>({
    addOptions: () => ({ channelId }),
    addNodeView: () => ReactNodeViewRenderer(LiveBlockView),
  });

/** A live block: its name, its module's part with the data, and for who
 * writes the ways to change and remove it. A block whose module is off, or
 * that this version does not know, says so. */
function LiveBlockView({
  node,
  editor,
  extension,
  selected,
  updateAttributes,
  deleteNode,
}: NodeViewProps) {
  const { t } = useTranslation();
  const [changing, setChanging] = useState(false);
  const [title, setTitle] = useState<string>();
  const writes = useEditorState({ editor, selector: ({ editor: e }) => e.isEditable });
  const params = node.attrs.params as LiveBlockParams;
  const { channelId } = extension.options as { channelId: string };
  const { part, on, off } = useKind(channelId, String(node.attrs.kind), params);
  const name = title ?? t(part ? part.label : 'documents.live.unknown');
  const close = () => {
    setChanging(false);
  };
  return (
    <NodeViewWrapper
      as="section"
      aria-label={name}
      className={selected ? 'live-block selected' : 'live-block'}
    >
      <header className="live-block-head">
        <strong>{name}</strong>
        {writes && part && on && (
          <HeadButton
            label={t('documents.live.change', { name })}
            onClick={() => {
              setChanging(true);
            }}
          >
            <Settings2 aria-hidden />
          </HeadButton>
        )}
        {writes && (
          <HeadButton
            label={t('documents.live.remove', { name })}
            onClick={() => {
              if (editor.isEditable) deleteNode();
            }}
          >
            <Trash2 aria-hidden />
          </HeadButton>
        )}
      </header>
      <Shown
        part={part}
        on={on}
        off={off}
        params={params}
        channelId={channelId}
        onTitle={setTitle}
      />
      {/* Beside the editor, which would take the dialog's keys as its own. */}
      {changing &&
        part &&
        createPortal(
          <PartBoundary>
            <part.Settings
              channelId={channelId}
              params={params}
              onDone={(next) => {
                close();
                if (editor.isEditable) updateAttributes({ params: next });
              }}
              onClose={close}
            />
          </PartBoundary>,
          document.body,
        )}
    </NodeViewWrapper>
  );
}

/** A live block to read, outside an editor. */
export function LiveBlockToRead({
  kind,
  params,
  channelId,
}: {
  kind: string;
  params: LiveBlockParams;
  channelId: string;
}) {
  const { t } = useTranslation();
  const [title, setTitle] = useState<string>();
  const { part, on, off } = useKind(channelId, kind, params);
  const name = title ?? t(part ? part.label : 'documents.live.unknown');
  return (
    <section aria-label={name} className="live-block">
      <header className="live-block-head">
        <strong>{name}</strong>
      </header>
      <Shown
        part={part}
        on={on}
        off={off}
        params={params}
        channelId={channelId}
        onTitle={setTitle}
      />
    </section>
  );
}

function Shown({
  part,
  on,
  off,
  ...data
}: LiveBlockData & {
  part: LiveBlockPart | undefined;
  on: boolean;
  /** Says why it shows none while it is not on. */
  off: ReturnType<typeof useKind>['off'];
}) {
  const { t } = useTranslation();
  if (part && on) return <Data part={part} {...data} />;
  return <p className="hint">{t(part ? off : 'documents.live.unknownBody')}</p>;
}

/** The block's data, asked for once it comes into view. */
function Data({ part, params, ...data }: LiveBlockData & { part: LiveBlockPart }) {
  const [ref, seen] = useSeen<HTMLDivElement>();
  return (
    <div ref={ref} className={seen ? undefined : 'live-block-ahead'}>
      {seen && (
        <PartBoundary resetKey={JSON.stringify(params)}>
          <part.Block params={params} {...data} />
        </PartBoundary>
      )}
    </div>
  );
}

/** The part that shows blocks of a kind with these parameters, none when
 * no feature here does, whether it can show data here, and what it says
 * while it cannot. */
function useKind(channelId: string, kind: string, params: LiveBlockParams) {
  const kinds = useLiveBlockKinds().data;
  const serves = useServes(channelId);
  const part = slot('liveBlocks').find((b) => b.kind === kind && b.accepts(params));
  const here = part === undefined || serves(part);
  const on = here && kinds?.find((k) => k.kind === kind)?.on !== false;
  return { part, on, off: here ? 'documents.live.off' : 'documents.live.notHere' };
}

function HeadButton({
  label,
  onClick,
  children,
}: {
  label: string;
  onClick: () => void;
  children: ReactNode;
}) {
  return (
    <Button variant="ghost" size="sm" iconOnly aria-label={label} title={label} onClick={onClick}>
      {children}
    </Button>
  );
}
