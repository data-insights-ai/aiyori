// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { AutoLoad } from '../../../ui/lists/LoadMore';
import { useNames } from '../../people/directory';
import { useDateTime } from '../../people/preferences';
import { EditList } from '../automation';
import type { OpenDocument } from '../encrypted';
import type { Document } from '../queries';
import { PaneHead, type Version, VersionRows, VersionShown } from './parts';
import { useRestoreVersion, useVersion, useVersions } from './queries';
import { type SealedVersion, useRestoreSealed, useSealedVersions } from './sealed';

/** The versions of a document beside its text: the list, and the one
 * chosen as it read then, which whoever writes there may restore. `open`
 * is a sealed document as this device has it, whose versions it kept. */
export function VersionsPane({
  document,
  open,
  writes,
  onClose,
}: {
  document: Document;
  open?: OpenDocument | undefined;
  writes: boolean;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const [chosen, setChosen] = useState<Version | SealedVersion>();
  const at = useDateTime();
  const by = useAuthors();
  const back = () => {
    setChosen(undefined);
  };
  const one = { document, writes, onRestored: back };
  const list = open ? (
    <SealedList open={open} by={by} onChoose={setChosen} />
  ) : (
    <VersionList documentId={document.id} writes={writes} by={by} onChoose={setChosen} />
  );
  return (
    <section className="chat-pane chat-thread" aria-labelledby="versions-title">
      <PaneHead
        // The heading takes the focus as the pane changes.
        key={chosen?.version ?? 0}
        title={chosen ? at(chosen.createdAt) : t('documents.versions.title')}
        lede={chosen && by(chosen)}
        back={chosen && { label: t('documents.versions.all'), go: back }}
        onClose={onClose}
      />
      {!chosen && list}
      {chosen && !open && <OneVersion {...one} version={chosen} />}
      {chosen && open && 'text' in chosen && <OneSealed {...one} version={chosen} open={open} />}
    </section>
  );
}

function VersionList({
  documentId,
  writes,
  by,
  onChoose,
}: {
  documentId: string;
  writes: boolean;
  by: (version: Version) => string;
  onChoose: (version: Version) => void;
}) {
  const { t } = useTranslation();
  const list = useVersions(documentId);
  return (
    <VersionRows
      above={<EditList documentId={documentId} writes={writes} />}
      items={list.data?.pages.flatMap((p) => p.items)}
      error={list.error}
      noneBody={t('documents.versions.noneBody')}
      by={by}
      onChoose={onChoose}
    >
      <AutoLoad list={list} />
    </VersionRows>
  );
}

function SealedList({
  open,
  by,
  onChoose,
}: {
  open: OpenDocument;
  by: (version: Version) => string;
  onChoose: (version: SealedVersion) => void;
}) {
  const { t } = useTranslation();
  const { data, error } = useSealedVersions(open);
  const noneBody = t('documents.encrypted.noVersions');
  return <VersionRows items={data} error={error} noneBody={noneBody} by={by} onChoose={onChoose} />;
}

interface One {
  document: Document;
  writes: boolean;
  onRestored: () => void;
}

function OneVersion({ document, version, writes, onRestored }: One & { version: Version }) {
  const text = useVersion(document.id, version.version);
  const { mutate, isPending, error } = useRestoreVersion(document.id);
  const go = () => {
    mutate(version.version, { onSuccess: onRestored });
  };
  return (
    <VersionShown
      channelId={document.channelId}
      version={version}
      content={text.data && (text.data.content ?? {})}
      error={text.error}
      restore={writes ? { go, busy: isPending, error } : undefined}
    />
  );
}

function OneSealed({
  document,
  version,
  open,
  writes,
  onRestored,
}: One & { version: SealedVersion; open: OpenDocument }) {
  const { mutate, isPending, error } = useRestoreSealed(open);
  const go = () => {
    mutate(version.text.doc, { onSuccess: onRestored });
  };
  return (
    <VersionShown
      channelId={document.channelId}
      version={version}
      content={version.text.doc.toJSON() as Record<string, unknown>}
      error={null}
      restore={writes ? { go, busy: isPending, error } : undefined}
    />
  );
}

/** Who changed the text since the version before; of a sealed document,
 * whose device kept it. */
function useAuthors() {
  const { t } = useTranslation();
  const nameOf = useNames();
  return (v: Version | SealedVersion) => {
    const names = v.authors.map(nameOf).join(', ');
    if ('text' in v) return t('documents.encrypted.keptBy', { name: names });
    return names === '' ? t('documents.versions.byNobody') : t('documents.versions.by', { names });
  };
}
