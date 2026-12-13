// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  EmptyState,
  Panel,
  RecordActions,
  RecordCard,
  RecordDetail,
  Stack,
  Toolbar,
} from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { SignOnResult } from './SignOnButtons';
import { useLinkSignOn, useSignOnLinks, useSignOnOptions, useUnlink } from './signOnQueries';

/** The provider accounts a person signs in with: link one, remove one. */
export function SignOnLinks() {
  const { t } = useTranslation();
  const options = useSignOnOptions();
  const links = useSignOnLinks();
  const link = useLinkSignOn();
  const unlink = useUnlink();
  const providers = options.data?.providers ?? [];
  if (providers.length === 0 && links.data?.length === 0) return null;
  return (
    <Panel title={t('identity.signOn.links.title')}>
      <Stack gap={16}>
        <SignOnResult />
        <ErrorText
          error={links.error ?? link.error ?? unlink.error}
          conflict={t('identity.signOn.links.lastWayIn')}
        />
        {links.data?.length === 0 && (
          <EmptyState
            title={t('identity.signOn.links.none')}
            body={t('identity.signOn.links.noneBody')}
          />
        )}
        {links.data?.map((l) => (
          <RecordCard key={l.id} layout="row" title={l.providerName ?? l.issuer}>
            <RecordDetail>{l.issuer}</RecordDetail>
            <RecordActions>
              <Button
                variant="secondary"
                size="sm"
                aria-label={t('identity.signOn.links.remove', { name: l.providerName ?? l.issuer })}
                loading={unlink.isPending && unlink.variables === l.id}
                onClick={() => {
                  unlink.mutate(l.id);
                }}
              >
                {t('ui.remove')}
              </Button>
            </RecordActions>
          </RecordCard>
        ))}
        <Toolbar align="end">
          {providers.map((p) => (
            <Button
              key={p.id}
              variant="secondary"
              loading={link.isPending && link.variables === p.id}
              onClick={() => {
                link.mutate(p.id);
              }}
            >
              {t('identity.signOn.links.link', { name: p.name })}
            </Button>
          ))}
        </Toolbar>
      </Stack>
    </Panel>
  );
}
