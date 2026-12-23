// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Disclosure, EmptyState, Loading, Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import { useTimeZone } from '../../people';
import { zoned } from '../../../ui/when';

import { ErrorText } from '../../../ui/ErrorText';
import { type AssistantVersion, ratingReasons, useAssistantVersions } from './feedbackQueries';
import { useUsd, type Assistant, useUpdateAssistant } from '..';
import './feedback.css';
import { AutoLoad } from '../../../ui/lists/LoadMore';
import '../assistant.css';

/** How each saved version of an assistant did: its answers, failures,
 * cost and ratings, without who rated, newest first and older ones on
 * demand; an older version can be made the current one again.
 * agent_results.updated keeps it current. */
export function AssistantResults({ assistant }: { assistant: Assistant }) {
  const { t } = useTranslation();
  const versions = useAssistantVersions(assistant.id);
  const restore = useUpdateAssistant(assistant.id);
  if (versions.isPending) return <Loading label={t('ui.loading')} />;
  if (versions.error) return <ErrorText error={versions.error} />;
  const all = versions.data.versions;
  if (all.length === 0) return <EmptyState title={t('agents.results.none')} />;
  const use = (v: AssistantVersion) => {
    restore.mutate({
      version: assistant.version,
      provider: v.provider,
      model: v.model,
      instructions: v.instructions,
      browser: v.browser,
      workspace: v.workspace,
      web: v.web,
    });
  };
  return (
    <Stack gap={8}>
      <table className="version-results">
        <caption className="sr-only">
          {t('agents.results.caption', { name: assistant.displayName })}
        </caption>
        <thead>
          <tr>
            {(
              [
                'version',
                'model',
                'answers',
                'failed',
                'cost',
                'helpful',
                'unhelpful',
                'actions',
              ] as const
            ).map((column) => (
              <th key={column} scope="col">
                {t(`agents.results.${column}`)}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {all.map((v) => (
            <VersionRow key={v.version} version={v} pending={restore.isPending} onUse={use} />
          ))}
        </tbody>
      </table>
      <AutoLoad list={versions} />
      <ErrorText error={restore.error} conflict={t('agents.conflict')} />
      {all.map((v) => (
        <Disclosure
          key={v.version}
          title={t('agents.results.instructions', { version: v.version })}
          headingLevel={5}
        >
          <p className="assistant-instructions">
            {v.instructions || t('agents.results.noInstructions')}
          </p>
        </Disclosure>
      ))}
    </Stack>
  );
}

/** One version's results, and making an older one current again. */
function VersionRow({
  version: v,
  pending,
  onUse,
}: {
  version: AssistantVersion;
  pending: boolean;
  onUse: (v: AssistantVersion) => void;
}) {
  const { t, i18n } = useTranslation();
  const zone = useTimeZone();
  const usd = useUsd();
  const date = new Intl.DateTimeFormat(regional(i18n.language), {
    ...zoned(zone),
    dateStyle: 'medium',
  });
  return (
    <tr>
      <th scope="row">
        {t('agents.results.versionOf', {
          version: v.version,
          date: date.format(new Date(v.createdAt)),
        })}
        {v.current && ` · ${t('agents.results.current')}`}
      </th>
      <td>
        {v.model}
        {v.browser && ` · ${t('agents.results.browser')}`}
        {v.workspace && ` · ${t('agents.results.workspace')}`}
        {v.web && ` · ${t('agents.results.web')}`}
      </td>
      <td>{v.answers}</td>
      <td>{v.failed}</td>
      <td>{usd(v.costUsd)}</td>
      <td>{v.helpful}</td>
      <td>
        {v.unhelpful}
        <Reasons version={v} />
      </td>
      <td>
        {!v.current && (
          <Button
            variant="secondary"
            size="sm"
            disabled={pending}
            onClick={() => {
              onUse(v);
            }}
          >
            {t('agents.results.use', { version: v.version })}
          </Button>
        )}
      </td>
    </tr>
  );
}

/** Why its answers did not help, the reasons given at least once. */
function Reasons({ version }: { version: AssistantVersion }) {
  const { t } = useTranslation();
  const given = ratingReasons.filter((r) => version.reasons[r] > 0);
  if (given.length === 0) return null;
  const text = given
    .map((r) => `${t(`agents.rating.reasons.${r}`)}: ${String(version.reasons[r])}`)
    .join(', ');
  return <span className="hint"> ({text})</span>;
}
