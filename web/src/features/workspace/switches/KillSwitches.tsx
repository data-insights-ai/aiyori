// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  ConfirmDialog,
  Entry,
  EntryDetail,
  EntryList,
  Loading,
  Stack,
  Switch,
} from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import './switches.css';
import { type KillSwitch, useSetSwitch, useSwitches } from './switchQueries';

/** The text key of a switch's name: a part's dot would split the key. */
function nameKey(name: string): string {
  return `workspace.switches.names.${name.replace('.', '_')}`;
}

/** /admin/switches: every module's switch on a ruled line, a module's
 * parts in a list of their own under it. Each takes effect on change on
 * every server, so it is a switch, not a form; the section's heading is
 * the page's only title. */
export function KillSwitches() {
  const { t } = useTranslation();
  const switches = useSwitches();
  const set = useSetSwitch();
  const all = switches.data ?? [];
  // Off is off for everyone at once, so it asks first; on again does not.
  const [stopping, setStopping] = useState<string>();
  const toggle = (name: string) => (on: boolean) => {
    if (on) set.mutate({ name, on });
    else setStopping(name);
  };
  return (
    <Stack gap={16}>
      <p className="hint">{t('workspace.switches.intro')}</p>
      <ErrorText error={switches.error ?? set.error} />
      {switches.isPending && <Loading label={t('workspace.switches.loading')} shape="list" />}
      {switches.data && (
        <EntryList label={t('workspace.switches.modules')}>
          {all
            .filter((s) => s.module === undefined)
            .map((m) => {
              const parts = all.filter((s) => s.module === m.name);
              return (
                <Entry key={m.name}>
                  <SwitchRow entry={m} moduleOn pending={set.isPending} onToggle={toggle(m.name)} />
                  {parts.length > 0 && (
                    <EntryDetail>
                      <div className="kill-switch-parts">
                        <EntryList label={t(nameKey(m.name), { defaultValue: m.name })}>
                          {parts.map((p) => (
                            <Entry key={p.name}>
                              <SwitchRow
                                entry={p}
                                moduleOn={m.on && !m.forced}
                                pending={set.isPending}
                                onToggle={toggle(p.name)}
                              />
                            </Entry>
                          ))}
                        </EntryList>
                      </div>
                    </EntryDetail>
                  )}
                </Entry>
              );
            })}
        </EntryList>
      )}
      {stopping !== undefined && (
        <ConfirmDialog
          open
          title={t('workspace.switches.confirm.title', {
            name: t(nameKey(stopping), { defaultValue: stopping }),
          })}
          body={t('workspace.switches.confirm.body')}
          confirmLabel={t('workspace.switches.confirm.off')}
          cancelLabel={t('workspace.switches.confirm.cancel')}
          onConfirm={() => {
            setStopping(undefined);
            set.mutate({ name: stopping, on: false });
          }}
          onClose={() => {
            setStopping(undefined);
          }}
        />
      )}
    </Stack>
  );
}

function SwitchRow({
  entry,
  moduleOn,
  pending,
  onToggle,
}: {
  entry: KillSwitch;
  moduleOn: boolean;
  pending: boolean;
  onToggle: (on: boolean) => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const state = entry.forced
    ? t('workspace.switches.forced')
    : !moduleOn
      ? t('workspace.switches.moduleOff')
      : entry.on
        ? t('workspace.switches.on')
        : t('workspace.switches.off');
  return (
    <Switch
      id={`${id}-switch`}
      on={entry.on}
      onToggle={onToggle}
      title={t(nameKey(entry.name), { defaultValue: entry.name })}
      description={state}
      layout="row"
      disabled={pending || entry.forced}
    />
  );
}
