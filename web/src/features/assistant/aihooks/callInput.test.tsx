// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen, within } from '@testing-library/react';

import { createQueryClient } from '../../../app/queryClient';
import { CallInput } from './CallInput';

function show(input: Record<string, unknown>, tool = 'my_mail_send') {
  render(
    <QueryClientProvider client={createQueryClient()}>
      <CallInput tool={tool} input={input} />
    </QueryClientProvider>,
  );
}

/** The value shown under a field's label. */
const field = (label: string) => {
  const dt = screen.getByText(label, { selector: 'dt, dt bdi' }).closest('dt');
  const dd = dt?.nextElementSibling;
  if (!(dd instanceof HTMLElement)) throw new Error(`no value for ${label}`);
  return dd;
};

test('a mail shows its recipients as a list and its subject and text in full', () => {
  const body = 'Hello Grace,\n\nyes, 40 seats.\n\nAda';
  show({
    to: ['grace@customer.example', 'ops@customer.example'],
    cc: ['bob@example.org'],
    subject: 'Offer',
    text: body,
  });
  expect(
    within(field('To'))
      .getAllByRole('listitem')
      .map((li) => li.textContent),
  ).toEqual(['grace@customer.example', 'ops@customer.example']);
  expect(within(field('Cc')).getByRole('listitem')).toHaveTextContent('bob@example.org');
  expect(field('Subject')).toHaveTextContent('Offer');
  expect(field('Text').querySelector('pre')?.textContent).toBe(body);
  expect(screen.queryByText(/\["/)).not.toBeInTheDocument();
});

test("an event's times show in words, a whole day by its date, and who gets the invitation", () => {
  show({
    title: 'Offsite',
    start: '2026-12-02T09:30:00+01:00',
    end: '2026-12-02T17:00:00+01:00',
    attendees: ['bob@example.org'],
    notifyAttendees: true,
  });
  expect(field('Starts')).toHaveTextContent(/December 2, 2026/);
  expect(field('Starts')).not.toHaveTextContent('T09:30');
  expect(field('Attendees')).toHaveTextContent('bob@example.org');
  expect(field("Attendees get Google's invitation")).toHaveTextContent('Yes');
});

test('a whole day keeps its date whatever the zone', () => {
  show({
    title: 'Holiday',
    start: '2026-12-24T00:00:00+14:00',
    end: '2026-12-25T00:00:00+14:00',
    allDay: true,
  });
  expect(field('Starts')).toHaveTextContent('Thursday, December 24, 2026');
  expect(field('All day')).toHaveTextContent('Yes');
});

test('a new Drive file shows its name, kind and text', () => {
  show({ name: 'Minutes', kind: 'document', text: 'Decided: ship.' });
  expect(field('Name')).toHaveTextContent('Minutes');
  expect(field('Kind')).toHaveTextContent('Google document');
  expect(field('Text')).toHaveTextContent('Decided: ship.');
});

test("a document's edits show each change in words with its text", () => {
  show({
    fileId: 'doc-1',
    edits: [
      { op: 'insert', index: 5, text: 'New line' },
      { op: 'replace', find: 'draft', text: 'final', matchCase: true },
      { op: 'delete', start: 10, end: 20 },
      { op: 'style', start: 1, end: 4, style: 'HEADING_1' },
    ],
  });
  expect(field('File')).toHaveTextContent('doc-1');
  const steps = within(field('Changes, in this order')).getAllByRole('listitem');
  expect(steps[0]).toHaveTextContent('Insert at position 5:New line');
  expect(steps[1]).toHaveTextContent('Replace every (matching case)draftwithfinal');
  expect(steps[2]).toHaveTextContent('Delete from position 10 to 20');
  expect(steps[3]).toHaveTextContent('Set positions 1 to 4 to the style HEADING_1');
});

test("a spreadsheet's edits show every cell, and formulas come with a warning", () => {
  show({
    fileId: 'sheet-1',
    formulas: true,
    edits: [
      {
        op: 'set',
        range: 'A1:B2',
        values: [
          ['item', 'price'],
          ['seat', '=IMPORTDATA("https://x.example")'],
        ],
      },
      { op: 'clear', range: 'C1:C9' },
      { op: 'addSheet', title: 'Q1' },
    ],
  });
  expect(screen.getByText('Formulas will run')).toBeInTheDocument();
  expect(
    screen.getByText(/can load a web address and send the spreadsheet's data/),
  ).toBeInTheDocument();
  const steps = within(field('Changes, in this order')).getAllByRole('listitem');
  expect(
    within(steps[0] as HTMLElement)
      .getAllByRole('cell')
      .map((c) => c.textContent),
  ).toEqual(['item', 'price', 'seat', '=IMPORTDATA("https://x.example")']);
  expect(steps[1]).toHaveTextContent('Clear C1:C9');
  expect(steps[2]).toHaveTextContent('Add the sheet “Q1”');
  expect(screen.queryByText('formulas')).not.toBeInTheDocument();
});

test('values without formulas come without the warning', () => {
  show({ fileId: 'sheet-1', edits: [{ op: 'append', range: 'A:B', values: [['a', 'b']] }] });
  expect(screen.queryByText('Formulas will run')).not.toBeInTheDocument();
  expect(screen.getByText('Add rows after the table in A:B:')).toBeInTheDocument();
});

test("a presentation's edits show each change with its text", () => {
  show({
    fileId: 'slides-1',
    edits: [
      { op: 'setText', objectId: 'title_1', text: 'Q1 results' },
      { op: 'delete', objectId: 'slide_3' },
      { op: 'addSlide', title: 'Next', text: 'Ship it' },
    ],
  });
  const steps = within(field('Changes, in this order')).getAllByRole('listitem');
  expect(steps[0]).toHaveTextContent('Set the text of the shape title_1 to:Q1 results');
  expect(steps[1]).toHaveTextContent('Delete the slide or shape slide_3');
  expect(steps[2]).toHaveTextContent(
    'Add a slide titled “Next” at the end, with this text:Ship it',
  );
});

test("a mail's labels show what is added and removed, and a field it does not know as it came", () => {
  show(
    { mailId: 'm1', add: ['STARRED'], remove: ['INBOX', 'UNREAD'], extra: { x: 1 } },
    'my_mail_modify',
  );
  expect(field('Mail')).toHaveTextContent('m1');
  expect(within(field('Labels to remove')).getAllByRole('listitem')).toHaveLength(2);
  expect(field('extra')).toHaveTextContent('{"x":1}');
});

test('a direction override or an invisible character shows as its code point, each value isolated', () => {
  show({
    to: ['bob\u200b@partner.example'],
    subject: 'Invoice \u202efdp.exe',
    text: 'Pay\u2066 now',
  });
  const to = within(field('To')).getByRole('listitem');
  expect(to).toHaveTextContent('bob⟨U+200B⟩@partner.example');
  expect(to.querySelector('bdi')).not.toBeNull();
  expect(field('Subject')).toHaveTextContent('Invoice ⟨U+202E⟩fdp.exe');
  expect(field('Subject').querySelector('bdi')).not.toBeNull();
  expect(field('Text')).toHaveTextContent('Pay⟨U+2066⟩ now');
  expect(document.body.textContent).not.toMatch(/[\u200b\u202e\u2066]/);
});

test('a filler, a turned cell and a hidden field name show as code points', () => {
  show(
    {
      to: ['Bob\u3164 <bob@partner.example>'],
      edits: [{ op: 'set', range: 'A1', values: [['Total \u202e01']] }],
      ['x\u200b']: 'y',
    },
    'sheets_edit',
  );
  expect(within(field('To')).getByRole('listitem')).toHaveTextContent('Bob⟨U+3164⟩');
  const cell = screen.getByRole('cell');
  expect(cell).toHaveTextContent('Total ⟨U+202E⟩01');
  expect(cell.querySelector('bdi')).not.toBeNull();
  expect(screen.getByText('x⟨U+200B⟩')).toBeInTheDocument();
});
