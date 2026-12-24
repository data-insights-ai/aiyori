// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { CodeBlock, Fact, FactList, StatusPill } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import type { PreviewPart } from '../queries';

/** The data set applying creates, empty: who reads its rows, its columns
 * with their types and the one that is the key. */
export function DataSetPart({
  dataSet: d,
  channel,
}: {
  dataSet: NonNullable<PreviewPart['dataSet']>;
  channel: string;
}) {
  const { t } = useTranslation();
  const columns = d.columns.map((c) => `${c.name} (${t(`dataSets.type.${c.type}`)})`);
  return (
    <>
      <p>{t('templates.preview.dataSetIn', { channel })}</p>
      <FactList layout="rows">
        <Fact label={t('dataSets.audience')}>{t(`dataSets.audienceMode.${d.audience}`)}</Fact>
        <Fact label={t('dataSets.columns')}>{columns.join(', ')}</Fact>
        {d.keyColumn && <Fact label={t('dataSets.key')}>{d.keyColumn}</Fact>}
      </FactList>
    </>
  );
}

/** A new document's text, or a section's of the channel's document; a
 * section people wrote in stays, which is said instead. */
export function DocumentPart({
  document: d,
  channel,
}: {
  document: NonNullable<PreviewPart['document']>;
  channel: string;
}) {
  const { t } = useTranslation();
  if (!d.section)
    return (
      <>
        <p>{t('templates.preview.documentIn', { channel })}</p>
        <CodeBlock label={t('templates.preview.text')}>{d.markdown}</CodeBlock>
      </>
    );
  if (!d.writes)
    return (
      <>
        <p>{t('templates.preview.keepsSection', { channel })}</p>
        <StatusPill tone="neutral">{t('templates.preview.staysAsItIs')}</StatusPill>
      </>
    );
  return (
    <>
      <p>{t('templates.preview.fillsSection', { channel })}</p>
      <CodeBlock label={t('templates.preview.text')}>{d.markdown}</CodeBlock>
    </>
  );
}
