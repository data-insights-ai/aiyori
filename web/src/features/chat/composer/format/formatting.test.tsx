// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { state } from '../../mocks/chatState';
import { general, renderChat } from '../../testing';

// The composer formats as one writes and sends Markdown (CHAT-7), on the
// mocks, signed in as Ada.

const composer = () => screen.findByRole('textbox', { name: 'Message #general' });
const sent = async (markdown: string) => {
  await waitFor(() => {
    expect(state.messages.at(-1)?.markdown).toBe(markdown);
  });
};

test('Markdown typed turns into its format and is sent as Markdown', async () => {
  renderChat(`/channels/${general}`);
  const field = await composer();
  expect(field).toHaveAttribute('aria-multiline', 'true');
  await userEvent.type(field, 'ship **today** with `make release` snake_case');
  expect(within(field).getByText('today').tagName).toBe('STRONG');
  expect(within(field).getByText('make release').tagName).toBe('CODE');
  await userEvent.keyboard('{Enter}');
  await sent('ship **today** with `make release` snake_case');
});

/** Selects the field's whole text, as a drag or a double tap does. */
async function selectAll(field: HTMLElement) {
  await userEvent.click(field);
  await userEvent.keyboard('{Control>}a{/Control}');
}

const bar = () => screen.findByRole('toolbar', { name: 'Formatting' });

test('selected text shows the format bar, which formats it', async () => {
  renderChat(`/channels/${general}`);
  const field = await composer();
  // No toolbar stands there while nothing is selected.
  await userEvent.type(field, 'loud');
  expect(screen.queryByRole('toolbar', { name: 'Formatting' })).not.toBeInTheDocument();
  await selectAll(field);
  const format = within(await bar());
  const bold = format.getByRole('button', { name: 'Bold' });
  expect(bold).toHaveAttribute('aria-pressed', 'false');
  for (const name of [
    'Italic',
    'Strikethrough',
    'Link',
    'Code',
    'Quote',
    'Bulleted list',
    'Numbered list',
    'Code block',
  ])
    expect(format.getByRole('button', { name })).toBeInTheDocument();
  await userEvent.click(bold);
  await waitFor(() => {
    expect(field).toHaveFocus();
  });
  expect(bold).toHaveAttribute('aria-pressed', 'true');
  await userEvent.click(screen.getByRole('button', { name: 'Send' }));
  await sent('**loud**');
});

test('Alt+F10 moves into the bar, the arrows along it, Escape back to the text', async () => {
  renderChat(`/channels/${general}`);
  const field = await composer();
  await userEvent.type(field, 'quiet');
  await selectAll(field);
  const format = within(await bar());
  await userEvent.keyboard('{Alt>}{F10}{/Alt}');
  expect(format.getByRole('button', { name: 'Bold' })).toHaveFocus();
  await userEvent.keyboard('{ArrowRight}');
  expect(format.getByRole('button', { name: 'Italic' })).toHaveFocus();
  await userEvent.keyboard('{Enter}');
  await waitFor(() => {
    expect(field).toHaveFocus();
  });
  expect(within(field).getByText('quiet').tagName).toBe('EM');
  await userEvent.keyboard('{Alt>}{F10}{/Alt}{Escape}');
  await waitFor(() => {
    expect(field).toHaveFocus();
  });
});

test('Mod+Shift+U asks for a link address, Mod+K only for selected text', async () => {
  renderChat(`/channels/${general}`);
  const field = await composer();
  await userEvent.type(field, 'read ');
  // Without a selection Ctrl+K is left to the app's Jump to.
  expect(fireEvent.keyDown(field, { key: 'k', ctrlKey: true })).toBe(true);
  expect(screen.queryByRole('textbox', { name: 'Address' })).toBeNull();
  await userEvent.keyboard('{Control>}{Shift>}u{/Shift}{/Control}');
  const address = await screen.findByRole('textbox', { name: 'Address' });
  await waitFor(() => {
    expect(address).toHaveFocus();
  });
  await userEvent.clear(address);
  await userEvent.type(address, 'https://example.com/docs{Enter}');
  await waitFor(() => {
    expect(field).toHaveFocus();
  });
  expect(within(field).getByRole('link')).toHaveAttribute('href', 'https://example.com/docs');
  await userEvent.keyboard('{Enter}');
  await sent('read https://example.com/docs');
});

test('an address pasted over selected text links it', async () => {
  renderChat(`/channels/${general}`);
  const field = await composer();
  await userEvent.type(field, 'docs');
  await selectAll(field);
  await userEvent.paste('https://example.com/docs');
  expect(within(field).getByRole('link', { name: 'docs' })).toHaveAttribute(
    'href',
    'https://example.com/docs',
  );
  await userEvent.click(screen.getByRole('button', { name: 'Send' }));
  await sent('[docs](https://example.com/docs)');
});

test('a pasted Markdown table keeps its structure', async () => {
  renderChat(`/channels/${general}`);
  const field = await composer();
  await userEvent.click(field);
  await userEvent.paste('| a | b |\n| --- | --- |\n| 1 | 2 |');
  expect(within(field).getByRole('table')).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Send' }));
  await sent('| a   | b   |\n| --- | --- |\n| 1   | 2   |');
});

const drawn = '┌───┬───┐\n│ a │ b │\n├───┼───┤\n│ 1 │ 2 │\n└───┴───┘';

test('a table drawn in a terminal is pasted as a Markdown table, Undo gives it back', async () => {
  renderChat(`/channels/${general}`);
  const field = await composer();
  await userEvent.click(field);
  await userEvent.paste(`Results:\n${drawn}\nAll green.`);
  expect(within(field).getByRole('table')).toBeInTheDocument();
  await userEvent.keyboard('{Control>}z{/Control}');
  expect(within(field).queryByRole('table')).not.toBeInTheDocument();
  expect(field).toHaveTextContent('│ a │ b │');
  await userEvent.keyboard('{Control>}y{/Control}');
  expect(within(field).getByRole('table')).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Send' }));
  await sent('Results:\n\n| a   | b   |\n| --- | --- |\n| 1   | 2   |\n\nAll green.');
});

test('a table pasted with the caret in a table goes after that table', async () => {
  renderChat(`/channels/${general}`);
  const field = await composer();
  await userEvent.click(field);
  await userEvent.paste(drawn);
  await userEvent.paste(drawn);
  expect(within(field).getAllByRole('table')).toHaveLength(2);
  await userEvent.keyboard('{Control>}z{/Control}');
  expect(within(field).getAllByRole('table')).toHaveLength(1);
  expect(field).toHaveTextContent('│ a │ b │');
  await userEvent.keyboard('{Control>}y{/Control}');
  await userEvent.click(screen.getByRole('button', { name: 'Send' }));
  const table = '| a   | b   |\n| --- | --- |\n| 1   | 2   |';
  await sent(`${table}\n\n${table}`);
});

test('pasted Markdown is formatted', async () => {
  renderChat(`/channels/${general}`);
  const field = await composer();
  await userEvent.click(field);
  await userEvent.paste('- one\n- **two**');
  expect(within(field).getAllByRole('listitem')).toHaveLength(2);
  await userEvent.keyboard('{Enter}{Enter}{Enter}');
  await sent('- one\n- **two**');
});

test('in a list or code Enter goes on writing; an empty item ends the list, Ctrl+Enter sends', async () => {
  renderChat(`/channels/${general}`);
  const field = await composer();
  await userEvent.click(field);
  await userEvent.paste('- milk');
  await userEvent.keyboard('eggs');
  await userEvent.keyboard('{Enter}bread{Enter}{Enter}done');
  expect(within(field).getAllByRole('listitem')).toHaveLength(2);
  await userEvent.keyboard('{Control>}{Enter}{/Control}');
  await sent('- milkeggs\n- bread\n\ndone');

  await userEvent.paste('```\nlet a = 1;');
  await userEvent.keyboard('{Enter}let b = 2;{Control>}{Enter}{/Control}');
  await sent('```\nlet a = 1;\nlet b = 2;\n```');
});

test('Mod+K links the selected text', async () => {
  renderChat(`/channels/${general}`);
  const field = await composer();
  await userEvent.type(field, 'docs');
  await selectAll(field);
  await userEvent.keyboard('{Control>}k{/Control}');
  const address = await screen.findByRole('textbox', { name: 'Address' });
  await userEvent.clear(address);
  await userEvent.type(address, 'https://example.com/docs{Enter}');
  expect(within(field).getByRole('link', { name: 'docs' })).toHaveAttribute(
    'href',
    'https://example.com/docs',
  );
});
