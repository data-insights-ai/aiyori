// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Stack } from '@data-insights-ai/ui';
import { UserRound } from 'lucide-react';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import { useDemoVisit } from '..';
import { ErrorText } from '../../../ui/ErrorText';
import { useSignOnOptions } from '../signon';

/** On a demo instance, one button that starts a visit as a new account
 * with one click; nothing elsewhere, as the server offers no demo there. */
export function DemoVisit() {
  const { t } = useTranslation();
  const heading = useId();
  const demo = useSignOnOptions().data?.demo === true;
  const visit = useDemoVisit();
  if (!demo) return null;
  return (
    <section aria-labelledby={heading}>
      <Stack gap={8}>
        <h2 id={heading}>{t('identity.demo.title')}</h2>
        <p>{t('identity.demo.intro')}</p>
        <Button
          type="button"
          variant="secondary"
          size="lg"
          loading={visit.isPending}
          onClick={() => {
            visit.mutate();
          }}
        >
          <UserRound aria-hidden />
          {t('identity.demo.start')}
        </Button>
        <ErrorText error={visit.error} />
      </Stack>
    </section>
  );
}
