// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { http } from '../../../mocks/http';
import { server } from '../../../mocks/server';
import { openNew, openRecord } from '../../../test/dialogs';
import { me } from '../../chat/mocks/chatState';
import { renderPage } from '../../chat/testing';
import { Gallery } from '../gallery';
import { resetWrittenMock, templateMock, writeTemplateMock } from '../mocks/written';
import { TemplatesPage } from '../TemplatesPage';
import { SaveAsTemplateLink } from './SaveAsTemplateLink';
import type { Definition } from './queries';

// Settings → AI → Templates on the mocks, signed in as Ada, an admin: the
// templates people write, beside the shipped ones.

const sales: Definition = {
  id: 'sales',
  version: 1,
  texts: { en: { title: 'Sales helper', summary: 'Answers customers.' } },
  parts: [{ kind: 'agent', displayName: 'Sales helper', instructions: 'Be kind.' }],
};

beforeEach(resetWrittenMock);

test('a written template shows who sees it, and its author changes its texts and deletes it', async () => {
  const { id } = writeTemplateMock({ scope: 'person', authorId: me(), definition: sales });
  renderPage(TemplatesPage);
  const row = await openRecord('Sales helper');
  expect(screen.getByText('Only you')).toBeInTheDocument();
  await userEvent.click(row.getByRole('button', { name: 'Change or delete' }));
  const dialog = within(await screen.findByRole('dialog', { name: 'Sales helper' }));
  await userEvent.click(await dialog.findByRole('button', { name: /^Edit/ }));
  const instructions = dialog.getByRole('textbox', { name: 'Instructions' });
  await userEvent.clear(instructions);
  await userEvent.type(instructions, 'Be brief.');
  await userEvent.click(dialog.getByRole('radio', { name: /Everyone in the workspace/ }));
  await userEvent.click(dialog.getByRole('button', { name: 'Save' }));
  await waitFor(() => {
    expect(templateMock(id)).toMatchObject({ version: 2, scope: 'workspace' });
  });
  expect(templateMock(id)?.definition.parts[0]).toMatchObject({ instructions: 'Be brief.' });

  await userEvent.click(await dialog.findByRole('button', { name: 'Delete template' }));
  const confirm = within(await screen.findByRole('dialog', { name: 'Delete template' }));
  await userEvent.click(confirm.getByRole('button', { name: 'Delete template' }));
  await waitFor(() => {
    expect(screen.queryByRole('heading', { name: 'Sales helper' })).not.toBeInTheDocument();
  });
  expect(templateMock(id)).toBeUndefined();
});

test('a template is imported from its file, and a file that is none is refused', async () => {
  renderPage(TemplatesPage);
  const dialog = await openNew('Import template');
  const field = dialog.getByLabelText(/Template file/, { selector: 'input' });
  await userEvent.upload(field, new File(['[]'], 'list.json', { type: 'application/json' }));
  await userEvent.click(dialog.getByRole('button', { name: 'Import' }));
  expect(await dialog.findByText('This file holds no template.')).toBeInTheDocument();
  await userEvent.upload(
    field,
    new File([JSON.stringify(sales)], 'sales.json', { type: 'application/json' }),
  );
  await userEvent.click(dialog.getByRole('button', { name: 'Import' }));
  expect(await screen.findByRole('button', { name: 'Sales helper' })).toBeInTheDocument();
});

test('an agent is saved as a template once its texts are read', async () => {
  const saved = vi.fn();
  renderPage(() => <Gallery from="0193a5d0-0000-7000-9000-000000000001" onSaved={saved} />);
  const choice = within(await screen.findByRole('dialog', { name: 'Save as template' }));
  await userEvent.click(choice.getByRole('button', { name: 'Continue' }));
  const texts = within(await screen.findByRole('dialog', { name: 'Check the texts' }));
  const title = texts.getByRole('textbox', { name: 'Title' });
  await userEvent.clear(title);
  await userEvent.type(title, 'Answers');
  // Made from the agent's name, and in the exported file's.
  expect(texts.getByRole('textbox', { name: 'Short name' })).toHaveValue('agent');
  expect(texts.getByRole('region', { name: 'Values to fill in' })).toBeInTheDocument();
  await userEvent.click(texts.getByRole('button', { name: 'Save template' }));
  await waitFor(() => {
    expect(saved).toHaveBeenCalled();
  });
  expect(await screen.findByRole('button', { name: 'Answers' })).toBeInTheDocument();
});

test('who may neither apply nor write reads the gallery alone', async () => {
  const all = { mayApply: false, mayWritePerson: false, mayWriteWorkspace: false };
  const written = writeTemplateMock({ definition: sales, manageable: false });
  server.use(
    http.get('/agent-templates', ({ response }) =>
      response(200).json({
        items: [{ ...written, texts: sales.texts }],
        viewer: all,
      }),
    ),
  );
  renderPage(TemplatesPage);
  const dialog = await openRecord('Sales helper');
  expect(dialog.getByText('Only admins apply templates in this workspace.')).toBeInTheDocument();
  expect(dialog.getByRole('button', { name: 'Apply' })).toBeDisabled();
  expect(dialog.getByRole('button', { name: 'Export' })).toBeEnabled();
  expect(dialog.queryByRole('button', { name: 'Change or delete' })).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Import template' })).not.toBeInTheDocument();
});

test('every text that goes along is read before it is shared, also one of a list or a row', async () => {
  const { id } = writeTemplateMock({
    definition: {
      ...sales,
      parts: [
        {
          kind: 'workflow',
          scope: 'channel',
          name: 'Ask',
          definition: {
            trigger: { kind: 'message', words: ['Contoso offer'] },
            steps: [
              { id: 'contoso', kind: 'poll', question: 'Who?', options: ['Contoso GmbH', 'Us'] },
              { id: 'row', kind: 'dataset', cells: { Customer: 'Contoso AG' } },
            ],
          },
        },
      ] as unknown as Definition['parts'],
    },
  });
  renderPage(TemplatesPage);
  const row = await openRecord('Sales helper');
  await userEvent.click(row.getByRole('button', { name: 'Change or delete' }));
  const dialog = within(await screen.findByRole('dialog', { name: 'Sales helper' }));
  await userEvent.click(await dialog.findByRole('button', { name: /^Edit/ }));
  expect(dialog.getByRole('textbox', { name: 'Words 1' })).toHaveValue('Contoso offer');
  expect(dialog.getByRole('textbox', { name: 'Customer' })).toHaveValue('Contoso AG');
  // What links the steps is read alone.
  expect(dialog.getByText('contoso, row')).toBeInTheDocument();
  const option = dialog.getByRole('textbox', { name: 'Options 1' });
  await userEvent.clear(option);
  await userEvent.type(option, 'A customer');
  await userEvent.click(dialog.getByRole('button', { name: 'Save' }));
  await waitFor(() => {
    expect(JSON.stringify(templateMock(id)?.definition)).toContain('"options":["A customer","Us"]');
  });
});

const saveLink = () => <SaveAsTemplateLink assistantId="0193a5d0-0000-7000-9000-000000000001" />;

test('an agent is offered to be saved as a template', async () => {
  renderPage(saveLink);
  expect(await screen.findByRole('link', { name: 'Save as template' })).toBeInTheDocument();
});

test('who may write no template is not offered to save one', async () => {
  const asked = vi.fn();
  server.use(
    http.get('/agent-templates', ({ response }) => {
      asked();
      return response(200).json({
        items: [],
        viewer: { mayApply: true, mayWritePerson: false, mayWriteWorkspace: false },
      });
    }),
  );
  renderPage(saveLink);
  await waitFor(() => {
    expect(asked).toHaveBeenCalled();
  });
  expect(screen.queryByRole('link', { name: 'Save as template' })).not.toBeInTheDocument();
});
