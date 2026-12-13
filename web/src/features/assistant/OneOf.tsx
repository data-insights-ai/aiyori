// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { EmptyState, Panel, Select, Stack } from '@data-insights-ai/ui';
import { type ReactNode, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

/** An assistant (or a channel) whose records a scope shows. */
export interface OwnerChoice {
  id: string;
  name: string;
}

/**
 * The assistant a scope shows, picked in its toolbar: `children` gets the
 * chosen one and the picker to put there. Without a choice it says why
 * the scope is empty.
 */
export function OneOf({
  kind,
  label,
  choices,
  children,
}: {
  kind: 'assistant';
  label: string;
  choices: OwnerChoice[];
  children: (id: string, picker: ReactNode) => ReactNode;
}) {
  const { t } = useTranslation();
  const id = useId();
  const [picked, setPicked] = useState<string | null>(null);
  const chosen = (choices.some((c) => c.id === picked) ? picked : null) ?? choices[0]?.id;
  const picker = (
    <Select
      id={`${id}-owner`}
      label={label}
      value={chosen ?? ''}
      onChange={(event) => {
        setPicked(event.target.value);
      }}
    >
      {choices.map((c) => (
        <option key={c.id} value={c.id}>
          {c.name}
        </option>
      ))}
    </Select>
  );
  if (chosen) return children(chosen, picker);
  return (
    <Stack gap={16}>
      <Panel>
        <EmptyState
          title={t(`sections.scope.no.${kind}`)}
          body={t(`sections.scope.no.${kind}Body`)}
        />
      </Panel>
    </Stack>
  );
}
