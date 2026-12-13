// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Notice, Select, Stack } from '@data-insights-ai/ui';
import { type TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../ui/ErrorText';
import { AccountField } from '../identity/accounts';
import { type ImportPerson, type ImportPersonMapping, useImportPeople } from './importQueries';
import { AutoLoad } from '../../ui/lists/LoadMore';

/** What the admin changed, by username; the rest keep what the server holds. */
export type PeopleChoices = Record<string, ImportPersonMapping>;

/** The People step: each person of the team with where the import takes
 * them, an existing account (searched by name or address), a new account
 * or none. */
export function ImportPeople({
  id,
  runId,
  team,
  choices,
  onChoose,
}: {
  id: string;
  runId: string;
  team: string;
  choices: PeopleChoices;
  onChoose: (choices: PeopleChoices) => void;
}) {
  const { t } = useTranslation();
  const people = useImportPeople(runId, team);
  const rows = people.data?.pages.flatMap((p) => p.items) ?? [];
  return (
    <Stack variant="form">
      <Notice tone="neutral">{t('imports.peopleIntro')}</Notice>
      <ErrorText error={people.error} />
      <ul aria-label={t('imports.people')}>
        {rows.map((p) => (
          <PersonRow
            key={p.username}
            id={`${id}-person-${p.username}`}
            person={p}
            choice={choices[p.username]}
            onChange={(next) => {
              onChoose({ ...choices, [p.username]: next });
            }}
          />
        ))}
      </ul>
      <AutoLoad list={people} />
    </Stack>
  );
}

/** One person: who they were in Mattermost and where they go. */
function PersonRow({
  id,
  person,
  choice,
  onChange,
}: {
  id: string;
  person: ImportPerson;
  choice: ImportPersonMapping | undefined;
  onChange: (choice: ImportPersonMapping) => void;
}) {
  const { t } = useTranslation();
  const current = choice ?? {
    username: person.username,
    action: person.action,
    ...(person.accountId === undefined ? {} : { accountId: person.accountId }),
  };
  const name = person.displayName || person.username;
  return (
    <li>
      <Stack variant="form">
        <Select
          id={`${id}-action`}
          label={t('imports.personGoes', { name })}
          hint={personHint(t, person)}
          value={current.action}
          disabled={person.kept}
          onChange={(event) => {
            const action = event.target.value as ImportPersonMapping['action'];
            onChange({ username: person.username, action });
          }}
        >
          <option value="account">{t('imports.actions.account')}</option>
          <option value="new">{t('imports.actions.new')}</option>
          <option value="skip">{t('imports.actions.skip')}</option>
        </Select>
        {person.match && !person.kept && current.accountId !== person.match.accountId && (
          <Button
            variant="secondary"
            type="button"
            onClick={() => {
              if (person.match) {
                onChange({
                  username: person.username,
                  action: 'account',
                  accountId: person.match.accountId,
                });
              }
            }}
          >
            {t(`imports.match.${person.match.by}`, {
              name,
              account: person.match.accountName ?? '',
            })}
          </Button>
        )}
        {current.action === 'account' && !person.kept && (
          <AccountField
            id={`${id}-account`}
            label={t('imports.personAccount', { name })}
            kind="person"
            value={current.accountId ?? ''}
            onChange={(accountId) => {
              onChange({
                username: person.username,
                action: 'account',
                ...(accountId === '' ? {} : { accountId }),
              });
            }}
          />
        )}
      </Stack>
    </li>
  );
}

/** The person's address and teams, and why their row is as it is. */
function personHint(t: TFunction, p: ImportPerson) {
  const parts = [p.email ?? t('imports.noAddress')];
  if (p.kept && p.action === 'skip') parts.push(t('imports.keptRemoved'));
  else if (p.kept) parts.push(t('imports.kept', { name: p.accountName ?? '' }));
  else if (p.suggested) parts.push(t('imports.suggested'));
  if (p.deactivated) parts.push(t('imports.deactivated'));
  return parts.join(' · ');
}
