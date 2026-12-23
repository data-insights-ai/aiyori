// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  EmptyState,
  EmptyStateAction,
  Page,
  PageHeader,
  PageHeaderTitle,
} from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import { ProblemError } from '../../api/problem';

/** Whether a read by the address's id says that nothing is there: not
 * found, which is also the answer to someone who may not see it, or an
 * id that is none. Trying again would not help. */
export function isMissing(error: Error | null): boolean {
  return error instanceof ProblemError && (error.status === 404 || error.status === 400);
}

/** The page of an address with nothing behind it, or nothing for this
 * person: its kind as the heading, what may have happened, and a way on. */
export function MissingPage({ kind, title, body }: { kind: string; title: string; body: string }) {
  const { t } = useTranslation();
  return (
    <Page width="list">
      <PageHeader>
        <PageHeaderTitle>{kind}</PageHeaderTitle>
      </PageHeader>
      <EmptyState title={title} body={body}>
        <EmptyStateAction>
          <Button variant="secondary" render={<Link to="/" />}>
            {t('ui.missing.home')}
          </Button>
        </EmptyStateAction>
      </EmptyState>
    </Page>
  );
}
