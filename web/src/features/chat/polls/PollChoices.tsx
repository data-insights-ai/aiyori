// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Checkbox, ChoiceGroup, LevelMeter, Radio } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { useNames } from '../../people/directory';
import type { Poll } from './pollQueries';
import { useResultText } from './results';

type Vote = { userId: string; values: { choice?: { selected?: string[] } } };

/**
 * A poll's options as one radio or checkbox group, a `fieldset` named by
 * the question, which the message's text shows above it. Where the counts
 * are shown each option has its result as text ("3 of 7 votes, 43 %")
 * and its bar beside it, and on an open ballot who chose it.
 */
export function PollChoices({
  poll,
  question,
  name,
  chosen,
  onChoose,
  disabled,
  hint,
  votes,
}: {
  poll: Poll;
  question: string;
  /** The inputs' shared name, so the browser treats them as one choice. */
  name: string;
  chosen: readonly string[];
  onChoose: (next: string[]) => void;
  disabled: boolean;
  hint: string;
  /** Who chose what, on an open ballot. */
  votes: readonly Vote[] | undefined;
}) {
  const { t } = useTranslation();
  const names = useNames();
  const resultText = useResultText();
  const Control = poll.multiple ? Checkbox : Radio;
  return (
    <ChoiceGroup legend={question} hideLegend disabled={disabled} hint={hint}>
      {poll.options.map((o) => {
        const id = `${name}-${o.value}`;
        const result = poll.countsShown ? resultText(o, poll) : '';
        const voters = (votes ?? [])
          .filter((v) => v.values.choice?.selected?.includes(o.value))
          .map((v) => names(v.userId));
        const more = o.votes - voters.length;
        return (
          <div key={o.value} className="poll-option">
            <Control
              id={id}
              name={name}
              value={o.value}
              label={o.label}
              description={result}
              checked={chosen.includes(o.value)}
              onChange={(e) => {
                const rest = chosen.filter((v) => v !== o.value);
                if (!poll.multiple) onChoose([o.value]);
                else onChoose(e.target.checked ? [...rest, o.value] : rest);
              }}
            />
            {poll.countsShown && (
              // The text above says the same; the bar is for the eye.
              <div aria-hidden className="poll-bar">
                <LevelMeter
                  label={o.label}
                  value={o.votes}
                  max={Math.max(poll.voters, 1)}
                  segments="continuous"
                  valueText={result}
                />
              </div>
            )}
            {votes && voters.length > 0 && (
              <p className="poll-voters">
                {more > 0
                  ? t('chat.poll.chosenByMore', { names: voters.join(', '), count: more })
                  : t('chat.poll.chosenBy', { names: voters.join(', ') })}
              </p>
            )}
          </div>
        );
      })}
    </ChoiceGroup>
  );
}
