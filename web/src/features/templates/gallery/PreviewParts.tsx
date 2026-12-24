// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  CodeBlock,
  Fact,
  FactList,
  Notice,
  NoticeBody,
  NoticeText,
  NoticeTitle,
  Stack,
  StatusPill,
} from '@data-insights-ai/ui';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import { useChannelLabel } from '../../chat/channels';
import { useMe } from '../../identity';
import type { Preview, PreviewPart } from '../queries';
import { ChannelPart } from './ChannelPart';
import { DataSetPart, DocumentPart } from './ContentParts';
import { useProblemText } from './values';
import '../templates.css';

type Node = Record<string, unknown> & { kind?: unknown; id?: unknown };
type Payer = NonNullable<PreviewPart['workflow']>['payers'][number];

/**
 * What applying creates, part by part, as the server rendered it: a new
 * channel with its members and each guest; the
 * assistant with its instructions, provider, model and whether a key is
 * in place; each membership; each workflow with its trigger, every step's
 * texts and who pays each assistant step; each data set with who reads it;
 * each skill with its files and whether applying approves it; each document's
 * text; and for a part the caller may not create,
 * why its operation refuses it.
 */
export function PreviewParts({ preview }: { preview: Preview }) {
  const assistant = preview.parts.find((p) => p.agent)?.agent?.displayName ?? '';
  // A channel applying creates has no id yet: the parts in it name its part.
  const created = (part: number) =>
    preview.parts.find((p) => p.part === part && p.channel)?.channel?.name ?? '';
  return (
    <Stack gap={16}>
      {preview.parts.map((p, i) => (
        <PartView
          key={`${String(p.part)}-${String(i)}`}
          part={p}
          assistant={assistant}
          {...(p.channelPart === undefined ? {} : { newChannel: `#${created(p.channelPart)}` })}
        />
      ))}
    </Stack>
  );
}

function PartView({
  part,
  assistant,
  newChannel,
}: {
  part: PreviewPart;
  assistant: string;
  /** The name of the channel applying creates for this part. */
  newChannel?: string;
}) {
  const { t } = useTranslation();
  const id = useId();
  const channel = useChannelLabel(useMe().data?.id ?? '');
  const place = newChannel ?? (part.channelId === undefined ? '' : channel(part.channelId));
  const title = titleOf(part, place, (section) => t(`templates.section.${section}`));
  const joins = part.alreadyMember ? 'templates.preview.alreadyMember' : 'templates.preview.joins';
  return (
    <section className="template-part" aria-labelledby={id}>
      <h4 id={id} className="template-part-title">
        {t(`templates.part.${part.kind}`, { name: title })}
      </h4>
      <Stack gap={12}>
        {part.refusal && <Refusal refusal={part.refusal} />}
        {part.channel && <ChannelPart channel={part.channel} />}
        {part.agent && <AssistantPart assistant={part.agent} />}
        {part.kind === 'membership' && <p>{t(joins, { agent: assistant, channel: place })}</p>}
        {part.dataSet && <DataSetPart dataSet={part.dataSet} channel={place} />}
        {part.workflow && (
          <WorkflowPart
            workflow={part.workflow}
            channel={place}
            inNewChannel={newChannel !== undefined}
            assistant={assistant}
            channelName={channel}
          />
        )}
        {part.skill && <SkillPart skill={part.skill} />}
        {part.document && <DocumentPart document={part.document} channel={place} />}
      </Stack>
    </section>
  );
}

/** What a part is called in its heading; a skill has no name here. */
function titleOf(part: PreviewPart, place: string, section: (name: string) => string): string {
  if (part.channel) return `#${part.channel.name}`;
  if (part.kind === 'membership') return place;
  if (part.document) return part.document.title ?? section(part.document.section ?? '');
  return part.agent?.displayName ?? part.dataSet?.name ?? part.workflow?.name ?? '';
}

function Refusal({ refusal }: { refusal: NonNullable<PreviewPart['refusal']> }) {
  const { t, i18n } = useTranslation();
  const problem = useProblemText();
  const key = `templates.refusal.${refusal.code}`;
  return (
    <Notice tone="danger">
      <NoticeText>
        <NoticeTitle>{i18n.exists(key) ? t(key) : refusal.message}</NoticeTitle>
        {(refusal.problems ?? []).length > 0 && (
          <NoticeBody>
            <ul className="template-problems">
              {(refusal.problems ?? []).map((p) => (
                <li key={`${p.path}-${p.code}-${p.message}`}>{problem(p)}</li>
              ))}
            </ul>
          </NoticeBody>
        )}
      </NoticeText>
    </Notice>
  );
}

function AssistantPart({ assistant: a }: { assistant: NonNullable<PreviewPart['agent']> }) {
  const { t } = useTranslation();
  return (
    <>
      <FactList layout="columns">
        <Fact label={t('templates.preview.agentIs')}>
          {t(a.agentId ? 'templates.preview.existing' : 'templates.preview.new')}
        </Fact>
        <Fact label={t('templates.preview.model')}>{`${a.provider} · ${a.model}`}</Fact>
        <Fact label={t('templates.preview.key')}>
          {a.keyed ? (
            <StatusPill tone="ok">{t('templates.preview.keyed')}</StatusPill>
          ) : (
            <StatusPill tone="warn">
              {t('templates.preview.noKey', { provider: a.provider })}
            </StatusPill>
          )}
        </Fact>
      </FactList>
      <CodeBlock label={t('templates.preview.instructions')}>{a.instructions}</CodeBlock>
      {a.keepsInstructions && <p>{t('templates.preview.keepsInstructions')}</p>}
    </>
  );
}

/** A workflow's trigger and steps, nested ones after the step they
 * belong to, each with every value it holds. */
function WorkflowPart({
  workflow,
  channel,
  inNewChannel,
  assistant,
  channelName,
}: {
  workflow: NonNullable<PreviewPart['workflow']>;
  channel: string;
  inNewChannel: boolean;
  assistant: string;
  channelName: (id: string) => string;
}) {
  const { t } = useTranslation();
  const trigger: Node = workflow.definition.trigger;
  const steps = flatten(workflow.definition.steps);
  const own = workflow.scope === 'person';
  const names: Names = { assistant, channel: channelName, own };
  return (
    <>
      <p>
        {t(own ? 'templates.preview.workflowOwn' : 'templates.preview.workflowIn', { channel })}
      </p>
      {workflow.enabled ? (
        <p>{t('templates.preview.turnedOn')}</p>
      ) : (
        <StatusPill tone="warn">{t('templates.preview.turnedOff')}</StatusPill>
      )}
      <NodeView
        title={t('templates.preview.trigger', {
          kind: t(`workflows.trigger.${String(trigger.kind)}`, {
            command: typeof trigger.command === 'string' ? trigger.command : '',
          }),
        })}
        node={trigger}
        names={names}
      />
      {steps.map((step, i) => (
        <NodeView
          key={`${String(step.id)}-${String(i)}`}
          title={t('templates.preview.step', {
            n: i + 1,
            kind: t(`workflows.kind.${String(step.kind)}`),
          })}
          node={step}
          names={names}
          payers={workflow.payers.filter((p) => p.stepId === step.id)}
          {...(inNewChannel ? { newChannel: channel } : {})}
        />
      ))}
    </>
  );
}

/** Steps with the steps nested in them (a condition's branches) after them. */
function flatten(steps: readonly Node[]): Node[] {
  return steps.flatMap((s) => [
    s,
    ...Object.values(s)
      .filter((v): v is Node[] => Array.isArray(v) && v.every((x) => isNode(x)))
      .flatMap((nested) => flatten(nested)),
  ]);
}

const isNode = (v: unknown): v is Node =>
  typeof v === 'object' && v !== null && 'kind' in v && typeof v.kind === 'string';

/** What the ids and examples in a step are called: the template's
 * assistant, a channel, and in the applier's own workflow the direct
 * conversation with the assistant. */
interface Names {
  assistant: string;
  channel: (id: string) => string;
  own: boolean;
}

function NodeView({
  title,
  node,
  names,
  payers = [],
  newChannel,
}: {
  title: string;
  node: Node;
  names: Names;
  payers?: readonly Payer[];
  /** The channel applying creates for the workflow, which has no id a
   * payer could name. */
  newChannel?: string;
}) {
  const { t, i18n } = useTranslation();
  const paying = (p: Payer) => {
    if (p.side === 'personal') return t('templates.preview.youPay');
    const channel = p.channelId ? names.channel(p.channelId) : newChannel;
    return channel
      ? t('templates.preview.channelPays', { channel })
      : t('templates.preview.runChannelPays');
  };
  const direct = t('templates.preview.directWith', { agent: names.assistant });
  const fields = Object.entries(node).filter(([name]) => name !== 'kind' && name !== 'id');
  const label = (name: string) =>
    i18n.exists(`workflows.field.${name}`) ? t(`workflows.field.${name}`) : name;
  return (
    <div className="template-node">
      <h5 className="template-node-title">{title}</h5>
      <FactList layout="rows">
        {fields.map(([name, value]) => {
          const shown = valueText(name, value, names, direct);
          return shown === undefined ? null : (
            <Fact key={name} label={label(name)}>
              <span className="template-text">{shown}</span>
            </Fact>
          );
        })}
        {payers.map((p) => (
          <Fact key={`payer-${p.stepId}`} label={t('templates.preview.pays')}>
            {paying(p)}
          </Fact>
        ))}
      </FactList>
    </div>
  );
}

/** A value as words: an assistant by the template's, a channel by name,
 * a list joined, a row's cells one per line; a nested step list shows as its own steps (undefined). */
function valueText(name: string, value: unknown, names: Names, direct: string): string | undefined {
  // The template's assistant fills every agent step (docs/explanation/templates.md).
  if (name === 'agentId') return names.assistant;
  if (typeof value === 'string') return places.includes(name) ? names.channel(value) : value;
  if (typeof value === 'number' || typeof value === 'boolean') return String(value);
  if (Array.isArray(value)) {
    if (value.some((v) => isNode(v))) return undefined;
    return value.map((v) => (typeof v === 'string' ? v : JSON.stringify(v))).join(', ');
  }
  if (typeof value !== 'object' || value === null) return undefined;
  // What applying creates stands as an example with its name: a data set,
  // a channel, or the direct conversation it opens.
  if ('example' in value && typeof value.example === 'string') {
    if (!places.includes(name)) return value.example;
    return names.own ? direct : `#${value.example}`;
  }
  return Object.entries(value)
    .map(([k, v]) => `${k}: ${typeof v === 'string' ? v : JSON.stringify(v)}`)
    .join('\n');
}

/** The fields of a step that hold a channel. */
const places = ['place', 'channelId', 'reads'];

function SkillPart({ skill }: { skill: NonNullable<PreviewPart['skill']> }) {
  const { t } = useTranslation();
  return (
    <>
      {skill.approves ? (
        <StatusPill tone="ok">{t('templates.preview.approves')}</StatusPill>
      ) : (
        <StatusPill tone="warn">{t('templates.preview.waits')}</StatusPill>
      )}
      {skill.files.map((f) => (
        <CodeBlock key={f.path} label={f.path}>
          {f.content}
        </CodeBlock>
      ))}
    </>
  );
}
