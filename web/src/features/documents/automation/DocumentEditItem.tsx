// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Notice, NoticeBody, NoticeText, NoticeTitle, TextLink } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { useTopic } from '../../../realtime/useTopic';
import { usePlaceName } from '../../chat';
import { ForeignInput, type Proposal } from '../../notify';
import { documentLink } from '../channel';
import { ChangePreview, ChangeText } from './ChangePreview';
import type { DocumentEditChange } from './queries';
import { Decision } from './Decision';
import { useWriter } from './useWriter';
import './automation.css';

type Suggested = components['schemas']['DocumentEditProposal'];

/** An edit automation suggests in a document, in Waiting for you: what it
 * takes away and puts there, decided in place, with the way to the text. */
export function DocumentEditItem({ proposal }: { proposal: Proposal }) {
  const { t } = useTranslation();
  const placeName = usePlaceName();
  const { line } = useWriter();
  const { documentId, title, edit } = proposal.details as unknown as Suggested;
  const channelId = proposal.channelId ?? '';
  // No page of the conversation is open here: its live blocks hear of a
  // change, and of readers who lost access, through this alone.
  useTopic(channelId && `channel:${channelId}`, undefined, false);
  const name = t('documents.edits.inDocument', { title });
  const comes = (c: DocumentEditChange) => {
    if (c.before !== undefined) return t('documents.edits.new');
    if (c.below === undefined) return t('documents.edits.comes');
    return c.below === ''
      ? t('documents.edits.comesFirst')
      : t('documents.edits.comesBelow', { text: c.below });
  };
  return (
    <section aria-label={name}>
      <Notice tone="neutral">
        <NoticeText>
          <NoticeTitle>{name}</NoticeTitle>
          <NoticeBody>
            {line(edit)}
            {' · '}
            <TextLink render={<Link {...documentLink({ id: documentId, channelId })} />}>
              {t('documents.edits.show', { place: placeName(channelId) })}
            </TextLink>
          </NoticeBody>
          {edit.changes.map((c, i) => {
            const id = `${edit.id}:${String(i)}`;
            return (
              <div key={id} className="edit-change">
                {c.gone && <p>{t('documents.edits.gone')}</p>}
                {c.before !== undefined && (
                  <>
                    <p>
                      {t(c.after === undefined ? 'documents.edits.goes' : 'documents.edits.old')}
                    </p>
                    <del>
                      <ChangeText id={`${id}:before`} text={c.before} channelId={channelId} />
                    </del>
                  </>
                )}
                {c.after !== undefined && (
                  <>
                    <p>{comes(c)}</p>
                    <ins>
                      <ChangePreview id={id} text={c.after} channelId={channelId} />
                    </ins>
                  </>
                )}
              </div>
            );
          })}
          <ForeignInput values={edit.foreignInput} />
          <Decision edit={edit} documentId={documentId} />
        </NoticeText>
      </Notice>
    </section>
  );
}
