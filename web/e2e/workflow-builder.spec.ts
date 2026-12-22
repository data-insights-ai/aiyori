// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from './test';

import { openDetails } from './chat';
import { openConversation } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';
import { addWorkflowStep, closeStepForm, openStepForm } from './workflows';

// Ada, an owner of #general, builds a workflow on its own page: "Add
// step" at a drop point, a parallel step's branches, a step moved into a
// branch without dragging, and nothing stored until "Save version".

test('a workflow is built on its own page and saved as a version', async ({ page }) => {
  await join(page, 'Ada');
  await openConversation(page, /^general/);
  await openDetails(page, 'Workflows');
  await page.getByRole('button', { name: 'New workflow' }).click();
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
