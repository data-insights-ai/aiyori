// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { render, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { matchOnly } from '../../test/media';
import { Collection, RecordRow, SectionName, useCreating } from './collection';
import { SideDialog } from '../page/dialogs';
import { TopBar, TopBarSlot } from '../page/TopBar';

// Where the focus goes when a row leaves (WCAG 2.4.3): on to "New …" from
// the row the person was on; nowhere when a realtime change or a refetch
// removes a row while they are elsewhere.

function Rows({ names }: { names: string[] }) {
  return (
    <section aria-label="Things">
      <h2>Things</h2>
      <input aria-label="Elsewhere" />
      <Collection title="Things" newLabel="New thing" onNew={() => undefined}>
        {names.map((n) => (
          <RecordRow key={n} title={n} onOpen={() => undefined} />
        ))}
      </Collection>
    </section>
  );
}

const settle = () => new Promise((resolve) => setTimeout(resolve));

test('a row removed while the focus is on it hands the focus to "New …"', async () => {
  const { rerender } = render(<Rows names={['One', 'Two']} />);
  screen.getByRole('button', { name: /^One/ }).focus();
  rerender(<Rows names={['Two']} />);
  await settle();
  expect(screen.getByRole('button', { name: 'New thing' })).toHaveFocus();
});

test('a row removed by a realtime change leaves the focus where it is', async () => {
  const { rerender } = render(<Rows names={['One', 'Two']} />);
  await userEvent.click(screen.getByRole('button', { name: /^One/ }));
  const elsewhere = screen.getByRole('textbox', { name: 'Elsewhere' });
  await userEvent.click(elsewhere);
  rerender(<Rows names={['Two']} />);
  await settle();
  expect(elsewhere).toHaveFocus();

  // Nothing focused, so the page keeps nothing focused.
  elsewhere.blur();
  rerender(<Rows names={[]} />);
  await settle();
  expect(document.body).toHaveFocus();
});

// On a phone the page's one card without a lede gives its action to the
// top bar, so it takes no line of its own.
test("on a phone a page's one list without a lede has its action in the top bar", () => {
  matchOnly('(max-width: 720px)');
  render(
    <TopBarSlot>
      <TopBar title="Things" back={<a href="/" />} backLabel="Back" />
      <SectionName value="Things">
        <Rows names={['One']} />
      </SectionName>
    </TopBarSlot>,
  );
  const bar = screen.getByRole('banner');
  expect(within(bar).getByRole('heading', { name: 'Things', level: 1 })).toBeInTheDocument();
  expect(within(bar).getByRole('button', { name: 'New thing' })).toBeInTheDocument();
});

function Creates() {
  const creating = useCreating();
  return (
    <main>
      <TopBarSlot>
        <TopBar title="Things" back={<a href="/" />} backLabel="Back" />
        <Collection title="Others" newLabel="New other" onNew={() => undefined} />
        <SectionName value="Things">
          <Collection title="Things" newLabel="New thing" onNew={creating.start} />
        </SectionName>
      </TopBarSlot>
      {creating.opened && <SideDialog title="New thing" onClose={creating.close} children="" />}
    </main>
  );
}

test('after a phone was turned, a closed create dialog gives the focus to the moved "New …"', async () => {
  const turn = matchOnly('(max-width: 720px)');
  render(<Creates />);
  const opener = screen.getByRole('button', { name: 'New thing' });
  await userEvent.click(opener);
  const dialog = await screen.findByRole('dialog', { name: 'New thing' });
  turn();
  expect(opener).not.toBeInTheDocument();
  await userEvent.click(within(dialog).getByRole('button', { name: 'Close' }));
  await waitFor(() => {
    expect(screen.getByRole('button', { name: 'New thing' })).toHaveFocus();
  });
});
