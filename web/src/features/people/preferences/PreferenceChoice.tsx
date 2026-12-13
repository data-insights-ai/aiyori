// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { ChoiceGroup } from '@data-insights-ai/ui';

import { type Preferences, usePreferenceValues, useUpdatePreferences } from './queries';

type Key = 'theme' | 'density' | 'timeFormat' | 'sendKey';

/** One preference as segments that save as they change. */
export function PreferenceChoice<K extends Key>({
  name,
  legend,
  options,
}: {
  name: K;
  legend: string;
  options: readonly { value: Preferences[K]; label: string }[];
}) {
  const prefs = usePreferenceValues();
  const update = useUpdatePreferences();
  return (
    <ChoiceGroup
      name={name}
      legend={legend}
      appearance="segments"
      value={prefs[name]}
      options={options}
      onChange={(value) => {
        const chosen = options.find((o) => o.value === value);
        if (chosen) update.mutate({ [name]: chosen.value });
      }}
    />
  );
}
