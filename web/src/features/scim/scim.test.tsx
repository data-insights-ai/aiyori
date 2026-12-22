// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { chatPages, renderChat } from '../chat/testing';
import { AgentsAdminPage } from '../invocations/admin';
import { ScimAdminPage } from './ScimAdmin';

// The provisioning mock (src/features/scim/mocks/scim.ts) starts without
// connections; the sign-on mock has one provider, Example SSO. Ada is an admin.
const pages = [...chatPages, { path: '/admin/provisioning', component: ScimAdminPage }];

test('an admin connects a provider, sees its token once, rotates it and removes the connection', async () => {
  renderChat('/admin/provisioning', pages);
  expect(await screen.findByText('No provisioning yet')).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Connect a provider' }));
  const form = within(await screen.findByRole('dialog', { name: 'Connect a provider' }));
  expect(form.getByRole('combobox', { name: 'Sign-on provider' })).toHaveValue(
    '0193a5d0-0000-7000-8000-0000000f0001',
  );
  await userEvent.click(form.getByRole('button', { name: 'Connect' }));
  const opened = await screen.findByRole('dialog', { name: 'Example SSO' });
  const dialog = within(opened);
  expect(opened).toHaveTextContent('aiyori_scim_mock_1');
  expect(opened).toHaveTextContent(/\/api\/v1\/scim\/v2/);
  expect(dialog.getByText('Copy the token now: it is shown only once.')).toBeInTheDocument();
  await userEvent.click(dialog.getByRole('button', { name: 'New token' }));
  await waitFor(() => {
    expect(opened).toHaveTextContent('aiyori_scim_mock_2');
  });
  await userEvent.click(
    dialog.getByRole('button', { name: 'Remove the provisioning of Example SSO' }),
  );
  const confirm = within(
    await screen.findByRole('dialog', { name: 'Remove the provisioning of Example SSO?' }),
  );
  await userEvent.click(confirm.getByRole('button', { name: 'Remove' }));
  await waitFor(() => {
    expect(screen.getByText('No provisioning yet')).toBeInTheDocument();
  });
});

test("the connection's account is a system account, never one of the agents", async () => {
  const router = renderChat('/admin/provisioning', [
    ...pages,
    { path: '/admin/agents', component: AgentsAdminPage },
  ]);
  await userEvent.click(await screen.findByRole('button', { name: 'Connect a provider' }));
  const form = within(await screen.findByRole('dialog', { name: 'Connect a provider' }));
  await userEvent.click(form.getByRole('button', { name: 'Connect' }));
  await screen.findByRole('dialog', { name: 'Example SSO' });
  await router.navigate({ to: '/admin/agents' });
  expect(await screen.findByRole('button', { name: /^Release Helper/ })).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: /^SCIM: Example SSO/ })).not.toBeInTheDocument();
});

test('without a free sign-on provider nothing can be connected, and the way to add one is linked', async () => {
  renderChat('/admin/provisioning', pages);
  await userEvent.click(await screen.findByRole('button', { name: 'Connect a provider' }));
  let form = within(await screen.findByRole('dialog', { name: 'Connect a provider' }));
  await userEvent.click(form.getByRole('button', { name: 'Connect' }));
  await userEvent.click(await screen.findByRole('button', { name: 'Close' }));
  // Example SSO, the one provider, has its connection now.
  await userEvent.click(await screen.findByRole('button', { name: 'Connect a provider' }));
  form = within(await screen.findByRole('dialog', { name: 'Connect a provider' }));
  expect(await form.findByText(/Every sign-on provider has a connection/)).toBeInTheDocument();
  expect(form.getByRole('link', { name: 'Open single sign-on' })).toHaveAttribute(
    'href',
    '/admin/sign-on',
  );
  expect(form.queryByRole('combobox')).not.toBeInTheDocument();
  expect(form.getByRole('button', { name: 'Connect' })).toBeDisabled();
});

test("an admin's own account is not handed over: it is made a member first", async () => {
  renderChat('/admin/provisioning', pages);
  await userEvent.click(await screen.findByRole('button', { name: 'Connect a provider' }));
  const form = within(await screen.findByRole('dialog', { name: 'Connect a provider' }));
  await userEvent.click(form.getByRole('button', { name: 'Connect' }));
  const dialog = within(await screen.findByRole('dialog', { name: 'Example SSO' }));
  const hand = async (name: string, id: string) => {
    await userEvent.type(dialog.getByRole('combobox', { name: 'Account' }), name);
    await userEvent.click(await screen.findByRole('option', { name: new RegExp(name) }));
    const external = dialog.getByRole('textbox', { name: /The provider's id for the person/ });
    await userEvent.clear(external);
    await userEvent.type(external, id);
    await userEvent.click(dialog.getByRole('button', { name: 'Hand over' }));
  };
  await hand('Ada', '00u-ada');
  expect(await dialog.findByText(/It is an admin or a compliance account/)).toBeInTheDocument();
  await hand('Bob', '00u-bob');
  expect(
    await dialog.findByText('The account is now managed by the provider.'),
  ).toBeInTheDocument();
});
