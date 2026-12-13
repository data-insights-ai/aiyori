// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { PanelLead, TextLink } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { InstallationApp } from '../../connectors';
import { googleConnector } from '../googleQueries';
import { GoogleMeet } from '../../meetings';

/** The handbook's setup list, a site of its own beside the app. */
const guide = '/docs/how-to/administer/google-workspace';

/**
 * Administration → Google Workspace: the OAuth client of the built-in
 * connector Google (the connectors feature's form), then, once it is set up,
 * Google Meet's transcripts and what Google brings (the meetings
 * feature's).
 */
export function GoogleWorkspace() {
  const { t } = useTranslation();
  return (
    <InstallationApp
      connector={googleConnector}
      removeBody={t('google.workspace.removeClientBody')}
      lead={
        <>
          <PanelLead>{t('google.workspace.intro')}</PanelLead>
          <p>
            <TextLink href={guide} trail="external">
              {t('google.workspace.guide')}
            </TextLink>
          </p>
        </>
      }
    >
      <GoogleMeet />
    </InstallationApp>
  );
}
