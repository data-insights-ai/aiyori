// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Menu, MenuItem, TextArea } from '@data-insights-ai/ui';
import { CalendarDays, ChevronDown, X } from 'lucide-react';
import { type KeyboardEvent, useEffect, useId, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { composing } from '../../../ui/composing';
import { ErrorText } from '../../../ui/ErrorText';
import { Markdown } from '../../chat/markdown';
import { useHasCalendar } from '../../google';
import type { Assistant } from '..';
import { QuickRequests } from './QuickRequests';
import { type Ask, type Writing, useSuggestion } from './useSuggestion';
import './drafthelp.css';

/** The longest instruction the API takes. */
const maxInstruction = 1000;

/**
 * Writing with one's agent, under the text it is about: the person says in
 * their own words what it should do, or presses what people often ask, and
 * reads its suggestion here. They ask on until it fits, each time about
 * the last suggestion; their own text changes only as they take one
 * (`onUse`), and nothing is sent. Their own words read the conversation,
 * so "answer Rene's question" works on an empty text too, and their
 * calendar while they let it.
 */
export function HelpPanel({
  at,
  helpers,
  onUse,
  onClose,
}: {
  at: Writing;
  helpers: readonly Assistant[];
  onUse: (text: string, name: string) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const [picked, setPicked] = useState<string>();
  const helper = helpers.find((a) => a.id === picked) ?? helpers[0];
  const suggestion = useSuggestion(at);
  const panel = useRef<HTMLElement>(null);
  // A run that failed takes its Stop away, and the focus with it.
  const { problem } = suggestion;
  useEffect(() => {
    if (problem !== undefined && document.activeElement === document.body) panel.current?.focus();
  }, [problem]);
  if (!helper) return null;
  const name = helper.displayName;
  const ask = (a: Ask) => {
    suggestion.ask(a, helper.id);
  };
  // What removes the button pressed hands its focus to the panel: the
  // field would bring a phone's keyboard in.
  const handOn = () => panel.current?.focus();
  return (
    <section
      ref={panel}
      tabIndex={-1}
      className="writing-help"
      aria-label={t('agents.draftHelp.title', { name })}
    >
      <div className="writing-help-head">
        <HelperChoice helpers={helpers} chosen={helper} onChoose={setPicked} />
        <Button
          type="button"
          variant="ghost"
          size="sm"
          iconOnly
          aria-label={t('agents.draftHelp.close')}
          title={t('agents.draftHelp.close')}
          onClick={onClose}
        >
          <X aria-hidden />
        </Button>
      </div>
      <Suggested
        suggestion={suggestion}
        name={name}
        onUse={() => {
          onUse(suggestion.text ?? '', name);
        }}
        onBack={() => {
          if (suggestion.busy) suggestion.stop();
          else suggestion.drop();
          handOn();
        }}
      />
      <OwnWords
        again={suggestion.ready}
        busy={suggestion.busy}
        name={name}
        onAsk={ask}
        onClose={onClose}
      />
      <QuickRequests
        empty={(suggestion.text ?? at.text).trim() === ''}
        busy={suggestion.busy}
        onAsk={(a) => {
          ask(a);
          if (a.preset === 'reply') handOn();
        }}
      />
    </section>
  );
}

/** Whose help it is; with several agents the person may use, which one. */
function HelperChoice({
  helpers,
  chosen,
  onChoose,
}: {
  helpers: readonly Assistant[];
  chosen: Assistant;
  onChoose: (agentId: string) => void;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const title = t('agents.draftHelp.title', { name: chosen.displayName });
  if (helpers.length < 2) return <strong>{title}</strong>;
  return (
    <Menu
      open={open}
      onOpenChange={setOpen}
      label={t('agents.draftHelp.agent')}
      trigger={(props) => (
        <Button {...props} type="button" variant="ghost" size="sm">
          {title}
          <ChevronDown aria-hidden />
        </Button>
      )}
    >
      {helpers.map((a) => (
        <MenuItem
          key={a.id}
          checked={a.id === chosen.id}
          onSelect={() => {
            setOpen(false);
            onChoose(a.id);
          }}
        >
          {a.displayName}
        </MenuItem>
      ))}
    </Menu>
  );
}

/** The suggestion as it is written, and what the person does with it. */
function Suggested({
  suggestion,
  name,
  onUse,
  onBack,
}: {
  suggestion: ReturnType<typeof useSuggestion>;
  name: string;
  onUse: () => void;
  /** Stops the one being written, or drops the one there is. */
  onBack: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const { text, busy, ready, problem } = suggestion;
  const state = busy ? 'writing' : ready ? 'ready' : undefined;
  return (
    <>
      {text !== undefined && (
        <div
          className="writing-help-text"
          role="group"
          aria-label={t('agents.draftHelp.suggestion')}
          aria-busy={busy}
          // It scrolls when it is long, so the keyboard must reach it.
          tabIndex={0}
        >
          <Markdown id={`${id}-suggestion`} text={text} />
        </div>
      )}
      <p role="status" className="writing-help-status">
        {problem ?? (state && t(`agents.draftHelp.${state}`, { name }))}
      </p>
      <ErrorText error={suggestion.error} />
      {(busy || ready) && (
        <div className="writing-help-actions">
          {ready && (
            <Button type="button" size="sm" onClick={onUse}>
              {t('agents.draftHelp.use')}
            </Button>
          )}
          <Button type="button" variant="ghost" size="sm" onClick={onBack}>
            {t(busy ? 'agents.draftHelp.stop' : 'agents.draftHelp.discard')}
          </Button>
        </div>
      )}
    </>
  );
}

/** What the agent should do, in the person's words: Enter asks (the panel
 * stands in the message's own form, which must not send), Shift+Enter adds
 * a line, Escape closes the help. */
function OwnWords({
  again,
  busy,
  name,
  onAsk,
  onClose,
}: {
  again: boolean;
  busy: boolean;
  name: string;
  onAsk: (ask: Ask) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const [words, setWords] = useState('');
  const [calendar, setCalendar] = useState(false);
  const hasCalendar = useHasCalendar();
  useFocusOnce(id);
  const off = busy || words.trim() === '';
  const ask = () => {
    if (off) return;
    onAsk({
      instruction: words.trim(),
      context: hasCalendar && calendar ? ['conversation', 'calendar'] : ['conversation'],
    });
    setWords('');
  };
  const onKeyDown = (event: KeyboardEvent) => {
    if (composing(event.nativeEvent)) return;
    if (event.key === 'Escape') {
      event.stopPropagation();
      onClose();
    }
    if (event.key === 'Enter' && !event.shiftKey) {
      event.preventDefault();
      ask();
    }
  };
  return (
    <>
      <TextArea
        id={id}
        label={t(again ? 'agents.draftHelp.change' : 'agents.draftHelp.words', { name })}
        {...(again ? {} : { hint: t('agents.draftHelp.wordsHint', { name }) })}
        labelTrack="prose"
        value={words}
        maxLength={maxInstruction}
        rows={1}
        onKeyDown={onKeyDown}
        onChange={(event) => {
          setWords(event.target.value);
        }}
      />
      <div className="writing-help-actions">
        <Button type="button" size="sm" variant="secondary" aria-disabled={off} onClick={ask}>
          {t('agents.draftHelp.ask')}
        </Button>
        {hasCalendar && (
          <Button
            type="button"
            size="sm"
            variant="ghost"
            aria-pressed={calendar}
            onClick={() => {
              setCalendar(!calendar);
            }}
          >
            <CalendarDays aria-hidden />
            {t('agents.draftHelp.calendar')}
          </Button>
        )}
      </div>
    </>
  );
}

/** Gives the field the focus as the help opens, once the menu or sheet
 * that opened it has handed the focus back. */
function useFocusOnce(id: string) {
  const field = useRef(id);
  useEffect(() => {
    const frame = requestAnimationFrame(() => {
      document.getElementById(field.current)?.focus();
    });
    return () => {
      cancelAnimationFrame(frame);
    };
  }, []);
}
