// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, ChoiceGroup } from '@data-insights-ai/ui';
import { Cloud, Plus, Sparkles } from 'lucide-react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { PartBoundary } from '../../../ui/PartBoundary';
import { FormDialog } from '../../../ui/page/dialogs';
import { useMe } from '../../identity';
import type { AgentKind, AgentPlace } from '../../slots';
import { useWorkspaceSettings } from '../../workspace';

type Runtime = AgentKind['runtime'];

const icons: Record<Runtime, typeof Cloud> = { hosted: Sparkles, external: Cloud };

/** Whether the person may make an agent that runs outside here: an admin
 * always, anyone else their own where the workspace lets everyone
 * (externalAgentCreation); undefined until both answers are in. The
 * server decides all the same. */
function useMayCreateExternal(place: AgentPlace): boolean | undefined {
  const settings = useWorkspaceSettings().data;
  const me = useMe().data;
  if (place === 'admin') return true;
  if (!settings || !me) return undefined;
  return settings.externalAgentCreation === 'everyone' || me.role === 'admin';
}

/**
 * "New agent" (docs/explanation/agents.md, "One thing: the agent"): its dialog first asks
 * where the agent runs, in Aiyori or outside, then opens that runtime's
 * own form (slot agentKinds). Where the person may not make one that
 * runs outside, that choice is offered disabled with the reason.
 */
export function NewAgent({
  place,
  kinds,
  onCreated,
}: {
  place: AgentPlace;
  kinds: readonly AgentKind[];
  onCreated: () => void;
}) {
  const { t } = useTranslation();
  const [step, setStep] = useState<'closed' | 'where' | Runtime>('closed');
  const close = () => {
    setStep('closed');
  };
  const New = kinds.find((k) => k.runtime === step)?.New;
  return (
    <>
      <Button
        variant="primary"
        size="sm"
        onClick={() => {
          setStep('where');
        }}
      >
        <Plus aria-hidden />
        {t('invocations.new.title')}
      </Button>
      {step === 'where' && (
        <WhereItRuns place={place} kinds={kinds} onChosen={setStep} onClose={close} />
      )}
      {New && (
        <PartBoundary>
          <New place={place} onCreated={onCreated} onClose={close} />
        </PartBoundary>
      )}
    </>
  );
}

/** The first step: where the new agent runs, as cards. */
function WhereItRuns({
  place,
  kinds,
  onChosen,
  onClose,
}: {
  place: AgentPlace;
  kinds: readonly AgentKind[];
  onChosen: (runtime: Runtime) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const mayExternal = useMayCreateExternal(place);
  const offered = (r: Runtime) => r === 'hosted' || mayExternal === true;
  const [chosen, setChosen] = useState<Runtime>('hosted');
  return (
    <FormDialog
      title={t('invocations.new.title')}
      lede={t('invocations.new.lede')}
      submitLabel={t('invocations.new.next')}
      pending={false}
      canSubmit={offered(chosen)}
      onClose={onClose}
      onSubmit={() => {
        onChosen(chosen);
      }}
    >
      <ChoiceGroup
        name={`${id}-runtime`}
        legend={t('invocations.new.where')}
        appearance="cards"
        value={chosen}
        onChange={(value) => {
          setChosen(value === 'external' ? 'external' : 'hosted');
        }}
        options={kinds.map(({ runtime }) => {
          const Icon = icons[runtime];
          return {
            value: runtime,
            label: t(`invocations.new.${runtime}`),
            description:
              offered(runtime) || mayExternal === undefined
                ? t(`invocations.new.${runtime}Hint`)
                : t('invocations.new.externalAdminsOnly'),
            icon: <Icon aria-hidden />,
            disabled: !offered(runtime),
          };
        })}
      />
    </FormDialog>
  );
}
