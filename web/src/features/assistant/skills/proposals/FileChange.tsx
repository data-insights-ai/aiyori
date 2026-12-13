// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { DiffMark, StatusPill } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { visible } from '../..';
import { lineDiff } from './lineDiff';
import type { ProposalFile } from './proposalQueries';

const decoder = new TextDecoder('utf-8', { fatal: true });

/** A side's bytes in base64 as text: undefined when the side lacks the
 * file, null when it is no UTF-8 text. */
export function textOf(content: string | undefined): string | null | undefined {
  if (content === undefined) return undefined;
  try {
    return decoder.decode(Uint8Array.from(atob(content), (c) => c.charCodeAt(0)));
  } catch {
    return null;
  }
}

/** What a proposal does with a file. */
export function changeOf(f: ProposalFile): 'added' | 'removed' | 'changed' | 'unchanged' {
  if (f.current === undefined) return 'added';
  if (f.proposed === undefined) return 'removed';
  return f.current === f.proposed ? 'unchanged' : 'changed';
}

/** One file of a proposal compared with the skill now, line by line:
 * each added and removed line is marked by the design system's DiffMark,
 * which says so aloud as well as by its sign and wash; every line shows
 * hidden and direction characters as their code, isolated so none turns
 * its neighbours around. */
export function FileChange({ file }: { file: ProposalFile }) {
  const { t } = useTranslation();
  const change = changeOf(file);
  const current = textOf(file.current);
  const proposed = textOf(file.proposed);
  // A side that is no text shows as a note; the other side's text still
  // shows, so text that replaces an asset is read before it is accepted.
  const binary =
    current === null && typeof proposed === 'string'
      ? 'binaryCurrent'
      : proposed === null && typeof current === 'string'
        ? 'binaryProposed'
        : current === null || proposed === null
          ? 'binary'
          : undefined;
  return (
    <section className="proposal-file" aria-label={file.path}>
      <h4 className="proposal-file-head">
        <code>
          <bdi>{visible(file.path)}</bdi>
        </code>
        <StatusPill
          tone={change === 'removed' ? 'danger' : change === 'unchanged' ? 'neutral' : 'warn'}
        >
          {t(`skills.proposals.${change}`)}
        </StatusPill>
      </h4>
      {binary && <p className="hint">{t(`skills.proposals.${binary}`)}</p>}
      {binary !== 'binary' && change !== 'unchanged' && (
        <ol className="proposal-diff">
          {lineDiff(current ?? '', proposed ?? '').map((line, i) => (
            <li key={i}>
              {line.kind === 'same' ? (
                <bdi>{visible(line.text)}</bdi>
              ) : (
                <DiffMark
                  change={line.kind}
                  sign
                  label={t(
                    line.kind === 'added'
                      ? 'skills.proposals.addedLine'
                      : 'skills.proposals.removedLine',
                  )}
                >
                  <bdi>{visible(line.text)}</bdi>
                </DiffMark>
              )}
            </li>
          ))}
        </ol>
      )}
    </section>
  );
}
