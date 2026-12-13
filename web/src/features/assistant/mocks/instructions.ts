// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { http } from '../../../mocks/http';
import { mockRealtime } from '../../../mocks/realtime';
import { problem } from '../../../mocks/problem';

// The organization's instructions for every assistant, in memory; the
// server's bound on their length.
const maxInstructions = 20000;
const state = { instructions: '' };

/** Starts over without instructions; reset calls it. */
export function resetInstructionsMock() {
  state.instructions = '';
}

export const instructionsHandlers = [
  http.get('/assistant-instructions', ({ response }) =>
    response(200).json({ instructions: state.instructions }),
  ),
  http.put('/assistant-instructions', async ({ request, response }) => {
    const text = (await request.json()).instructions.trim();
    if (text.length > maxInstructions)
      return response('default').json(problem(422), { status: 422 });
    state.instructions = text;
    mockRealtime.emit('public-channels', { type: 'assistant_instructions.changed' });
    return response(200).json({ instructions: state.instructions });
  }),
];
