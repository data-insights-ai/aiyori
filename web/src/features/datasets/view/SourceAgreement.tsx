// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, CodeBlock, Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { type DataSet, useAgreeToSource } from '../queries';

/** Asks the reader before a data set someone else made calls anything with
 * their connection: it names the tool and the arguments they agree to. */
export function SourceAgreement({ dataSet }: { dataSet: DataSet }) {
  const { t } = useTranslation();
  const agree = useAgreeToSource(dataSet.id);
  const { source } = dataSet;
  if (!source) return null;
  return (
    <Stack gap={8}>
      <p>{t('dataSets.agree.source', { tool: source.tool })}</p>
      <CodeBlock label={t('dataSets.source.arguments')}>
        {JSON.stringify(source.arguments, null, 2)}
      </CodeBlock>
      <div>
        <Button
          size="sm"
          loading={agree.isPending}
          onClick={() => {
            agree.mutate(source);
          }}
        >
          {t('dataSets.agree.sourceAction')}
        </Button>
      </div>
      <ErrorText error={agree.error} conflict={t('dataSets.agree.changed')} />
    </Stack>
  );
}
