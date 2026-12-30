// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Notice, NoticeBody, NoticeText, NoticeTitle } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import { zoned } from '../../../ui/when';
import { visible } from '..';
import { useMyChannels, usePlaceName } from '../../chat';
import { useTimeZone } from '../../people';
import { useClock } from '../../people/preferences';

type Input = Record<string, unknown>;

/** The fields of the writing tools' inputs, in the order a person reads
 * them: where it goes, who gets it, what it says, what it changes. */
const order = [
  'account',
  'channel',
  'mailId',
  'threadId',
  'replyAll',
  'to',
  'cc',
  'subject',
  'fileId',
  'name',
  'kind',
  'parentId',
  'calendarId',
  'eventId',
  'title',
  'start',
  'end',
  'allDay',
  'location',
  'attendees',
  'notifyAttendees',
  'add',
  'remove',
  'description',
  'text',
  'markdown',
  'edits',
] as const;

type Field = (typeof order)[number];

const lists = new Set<string>(['to', 'cc', 'attendees', 'add', 'remove']);
const flags = new Set<string>(['replyAll', 'allDay', 'notifyAttendees']);
const texts = new Set<string>(['description', 'text', 'markdown']);
const kinds = new Set(['document', 'spreadsheet', 'presentation', 'folder', 'text']);

const known = new Set<string>([...order, 'formulas']);

const str = (v: unknown): string =>
  visible(typeof v === 'string' ? v : v === undefined ? '' : JSON.stringify(v));

/**
 * What a writing call sets, field by field, every value in full and in
 * words: a recipient, a text, a time or an edit the person did not ask
 * for shows before it is made. Formulas come with a warning, since one
 * can load a web address and send the spreadsheet's data with it. A
 * field this list does not know shows as it came, and so does every field
 * of a `plain` call: another tool (a connector's) may mean something else
 * by the same name.
 */
export function CallInput({
  tool,
  input,
  plain = false,
}: {
  tool: string;
  input: Input;
  plain?: boolean;
}) {
  const { t } = useTranslation();
  const fields = plain ? [] : order.filter((k) => input[k] !== undefined);
  const others = Object.keys(input).filter((k) => plain || !known.has(k));
  return (
    <>
      {!plain && input.formulas === true && (
        <Notice tone="warn">
          <NoticeText>
            <NoticeTitle>{t('hooks.confirm.formulas')}</NoticeTitle>
            <NoticeBody>{t('hooks.confirm.formulasBody')}</NoticeBody>
          </NoticeText>
        </Notice>
      )}
      <dl className="msg-answer-input">
        {fields.map((key) => (
          <div key={key}>
            <dt>
              {t(
                `hooks.confirm.field.${tool === 'my_mail_modify' && key === 'mailId' ? 'mail' : key}`,
              )}
            </dt>
            <dd>
              <Value field={key} value={input[key]} allDay={input.allDay === true} />
            </dd>
          </div>
        ))}
        {others.map((key) => (
          <div key={key}>
            <dt>
              <bdi>{visible(key)}</bdi>
            </dt>
            <dd>
              <bdi>{str(input[key])}</bdi>
            </dd>
          </div>
        ))}
      </dl>
    </>
  );
}

function Value({ field, value, allDay }: { field: Field; value: unknown; allDay: boolean }) {
  const { t } = useTranslation();
  if (lists.has(field) && Array.isArray(value))
    return (
      <ul className="msg-answer-list">
        {value.map((v, i) => (
          <li key={i}>
            <bdi>{str(v)}</bdi>
          </li>
        ))}
      </ul>
    );
  if (flags.has(field)) return t(value === true ? 'hooks.confirm.on' : 'hooks.confirm.off');
  if (texts.has(field)) return <pre className="msg-answer-text">{str(value)}</pre>;
  if (field === 'channel') return <Channel value={str(value)} />;
  if (field === 'start' || field === 'end') return <When value={str(value)} allDay={allDay} />;
  if (field === 'kind' && kinds.has(str(value))) return t(`hooks.confirm.kind.${str(value)}`);
  if (field === 'edits' && Array.isArray(value)) return <Edits edits={value as Input[]} />;
  return <bdi>{str(value)}</bdi>;
}

/** The channel a call names by its id or as <#id>, by its name; one the
 * person is not in as it came, so nobody takes it for another. */
function Channel({ value }: { value: string }) {
  const place = usePlaceName();
  const mine = useMyChannels().data;
  const id = value.replace(/^<#|>$/g, '').toLowerCase();
  return <bdi>{mine?.some((c) => c.id === id) ? place(id) : value}</bdi>;
}

/** A time in the person's language and time zone; a whole day's, its date. */
function When({ value, allDay }: { value: string; allDay: boolean }) {
  const { i18n } = useTranslation();
  const zone = useTimeZone();
  const clock = useClock();
  // A whole day is the date as written, whatever the zone.
  const at = new Date(allDay ? `${value.slice(0, 10)}T00:00:00Z` : value);
  if (Number.isNaN(at.getTime())) return value;
  return at.toLocaleString(
    regional(i18n.language),
    allDay
      ? { dateStyle: 'full', timeZone: 'UTC' }
      : { dateStyle: 'full', timeStyle: 'short', ...zoned(zone), ...clock },
  );
}

/** A document's, a spreadsheet's or a presentation's edits, in order,
 * each in words with every text and cell it writes. */
function Edits({ edits }: { edits: Input[] }) {
  return (
    <ol className="msg-answer-edits">
      {edits.map((e, i) => (
        <li key={i}>
          <Edit edit={e} />
        </li>
      ))}
    </ol>
  );
}

type T = ReturnType<typeof useTranslation>['t'];

/** The words that lead an edit, undefined for an operation this list
 * does not know. */
function lead(t: T, e: Input): string | undefined {
  const at = {
    range: str(e.range),
    start: str(e.start),
    end: str(e.end),
    objectId: str(e.objectId),
  };
  const title = { title: str(e.title) };
  const leads: Record<string, () => string> = {
    insert: () =>
      e.index === undefined
        ? t('hooks.confirm.edit.insertEnd')
        : t('hooks.confirm.edit.insert', { index: str(e.index) }),
    delete: () =>
      e.objectId === undefined
        ? t('hooks.confirm.edit.deleteRange', at)
        : t('hooks.confirm.edit.deleteObject', at),
    style: () => t('hooks.confirm.edit.style', { ...at, style: str(e.style) }),
    set: () => t('hooks.confirm.edit.set', at),
    append: () => t('hooks.confirm.edit.append', at),
    clear: () => t('hooks.confirm.edit.clear', at),
    addSheet: () => t('hooks.confirm.edit.addSheet', title),
    setText: () => t('hooks.confirm.edit.setText', at),
    addSlide: () => t('hooks.confirm.edit.addSlide', title),
  };
  return leads[str(e.op)]?.();
}

/** One edit in words, with the text or the cells it writes. */
function Edit({ edit: e }: { edit: Input }) {
  const { t } = useTranslation();
  const text = e.text === undefined ? null : <pre className="msg-answer-text">{str(e.text)}</pre>;
  if (e.op === 'replace')
    return (
      <>
        {t(e.matchCase === true ? 'hooks.confirm.edit.replaceCase' : 'hooks.confirm.edit.replace')}
        <pre className="msg-answer-text">{str(e.find)}</pre>
        {t('hooks.confirm.edit.with')}
        {text ?? <pre className="msg-answer-text" />}
      </>
    );
  const words = lead(t, e);
  if (words === undefined) return <bdi>{str(e)}</bdi>;
  return (
    <>
      {words}
      {e.values === undefined ? null : <Cells values={e.values} />}
      {text}
    </>
  );
}

/** A range's values as the cells they fill, every one shown. */
function Cells({ values }: { values: unknown }) {
  const rows = Array.isArray(values)
    ? values.map((r) => (Array.isArray(r) ? r.map(str) : [str(r)]))
    : [];
  return (
    <div className="msg-answer-cells">
      <table>
        <tbody>
          {rows.map((r, i) => (
            <tr key={i}>
              {r.map((c, j) => (
                <td key={j}>
                  <bdi>{c}</bdi>
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
