// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Page } from '@playwright/test';

import { expect, test } from './test';

import { openDetails } from './chat';
import { onPhone, openConversation } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';
import { addWorkflowStep, closeStepForm, openStepForm } from './workflows';

// Ada, an owner of #general, builds a workflow on its own page: "Add
// step" at a drop point, a parallel step's branches, a step moved into a
// branch without dragging, and nothing stored until "Save version".

/** Signs in as Ada and opens the page of a new workflow of #general. */
async function openNewWorkflow(page: Page) {
  await join(page, 'Ada');
  await openConversation(page, /^general/);
  await openDetails(page, 'Workflows');
  await page.getByRole('button', { name: 'New workflow' }).click();
}

test('a workflow is built on its own page and saved as a version', async ({ page }) => {
  await openNewWorkflow(page);
  await expect(page.getByRole('heading', { name: 'New workflow', level: 1 })).toBeVisible();
  await expect(page).toHaveURL(/\/workflows\/new\?channel=/);

  await page.getByRole('textbox', { name: 'Name' }).fill('Welcome check');
  const when = await openStepForm(page, 'On a schedule', 'What starts it');
  await when
    .getByRole('combobox', { name: 'Starts' })
    .selectOption({ label: 'When someone joins' });
  await closeStepForm(page);

  await addWorkflowStep(
    page,
    'Add step at the end',
    'Run branches side by side',
    'Step 1: Run branches side by side',
  );
  await closeStepForm(page);
  const post = await addWorkflowStep(
    page,
    'Add step at the end',
    'Post a message',
    'Step 2: Post a message',
  );
  await post.getByRole('textbox', { name: 'Text' }).fill('Welcome!');
  await closeStepForm(page);
  await expectAccessible(page);

  // The post moves into the parallel step's second branch, by its button.
  await page
    .getByRole('group', { name: 'Step 2: Post a message' })
    .getByRole('button', { name: 'Move to branch' })
    .click();
  const move = page.getByRole('dialog', { name: 'Move Post a message to a branch' });
  await move
    .getByRole('combobox', { name: 'Branch' })
    .selectOption({ label: 'Run branches side by side parallel › Branch 2 of 2' });
  // The list follows the step without opening its form.
  await move.getByRole('button', { name: 'Move' }).click();
  const branch = page.getByRole('region', { name: 'Branch 2 of 2' });
  await expect(branch.getByRole('group', { name: 'Step 1: Post a message' })).toBeVisible();

  await page.getByRole('button', { name: 'Save version' }).click();
  await expect(page.getByRole('heading', { name: 'Welcome check', level: 1 })).toBeVisible();
  await expect(page).toHaveURL(/\/workflows\/[0-9a-f-]{36}$/);
  await expect(page.getByRole('button', { name: 'Save version' })).toBeDisabled();
  await expectAccessible(page);
});

test('a step posts to another channel, found by its name and kept once saved', async ({ page }) => {
  await openNewWorkflow(page);
  await page.getByRole('textbox', { name: 'Name' }).fill('Tell engineering');
  const post = await addWorkflowStep(
    page,
    'Add step at the end',
    'Post a message',
    'Step 1: Post a message',
  );
  await post.getByRole('textbox', { name: 'Text' }).fill('News from general.');
  await post
    .getByRole('combobox', { name: 'Channel', exact: true })
    .selectOption({ label: 'Another channel' });
  const channel = post.getByRole('combobox', { name: /^Channel: channel/ });
  await channel.fill('#engin');
  await page.getByRole('option', { name: '#engineering' }).click();
  await expect(channel).toHaveValue('#engineering');
  await expectAccessible(page);
  await closeStepForm(page);

  const saved = page.waitForRequest(
    (r) => r.method() === 'POST' && new URL(r.url()).pathname.endsWith('/workflows'),
  );
  await page.getByRole('button', { name: 'Save version' }).click();
  const body = (await saved).postDataJSON() as { definition: { steps: { place?: string }[] } };
  expect(body.definition.steps[0]?.place).toMatch(/^[0-9a-f-]{36}$/);
  await expect(page).toHaveURL(/\/workflows\/[0-9a-f-]{36}$/);

  // Opened again, the step names the channel, and another can take its place.
  await openStepForm(page, 'On a schedule', 'What starts it');
  await closeStepForm(page);
  const again = await openStepForm(page, 'Step 1: Post a message');
  const kept = again.getByRole('combobox', { name: /^Channel: channel/ });
  await expect(kept).toHaveValue('#engineering');
  await kept.fill('#gener');
  await page.getByRole('option', { name: '#general' }).click();
  await expect(kept).toHaveValue('#general');
});

test('a run shows each step of the workflow and the branch it took', async ({ page }) => {
  await join(page, 'Ada');
  await openConversation(page, /^general/);
  await openDetails(page, 'Workflows');
  await page.getByRole('button', { name: 'Welcome new members' }).click();
  await page.getByRole('region', { name: 'Latest runs' }).getByRole('button').first().click();
  const taken = page.getByRole('region', { name: /^Branch 2 of 2.*\(taken\)$/ });
  await expect(taken.getByText('Failed', { exact: true })).toBeVisible();
  const other = page.getByRole('region', { name: /^Branch 1 of 2.*\(not taken\)$/ });
  await expect(other.getByText('Not run', { exact: true })).toBeVisible();
  // The graph is the desk's; a step picked in it is marked in the list.
  const graph = page.getByRole('group', { name: 'Graph of the run' });
  if (onPhone(page)) {
    await expect(graph).toBeHidden();
  } else {
    await graph.getByRole('button', { name: /^hi/ }).click();
    await expect(taken.locator('[aria-current="step"]')).toBeVisible();
  }
  await expectAccessible(page);
});
