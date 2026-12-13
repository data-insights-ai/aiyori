// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { features } from '../app/features';
import type { FeatureMocks } from '../features/slots';
import { clientErrorHandlers, clientErrors } from './clientErrors';
import { http } from './http';

// One handler per API operation (AGENTS.md: the mock changes with the
// contract), so the web app runs without a backend. Each feature's mocks
// live beside it (src/features/<feature>/mocks/), listed by its manifest.
// They load one after another, in the features' order: a mock seeds its
// state when it loads, from the state of those before it.
async function load(): Promise<FeatureMocks[]> {
  const all: FeatureMocks[] = [];
  for (const feature of features) if (feature.mocks) all.push(await feature.mocks());
  return all;
}

const loaded = load();

/** Every feature's handlers, and the server's health and client error reports. */
export async function mockHandlers() {
  return [
    http.get('/health', ({ response }) => response(200).json({ status: 'ok', version: 'mock' })),
    ...clientErrorHandlers,
    ...(await loaded).flatMap((m) => m.handlers),
  ];
}

/** Resets every feature's mock state, in the features' order. */
export async function resetMocks() {
  clientErrors.length = 0;
  for (const m of await loaded) m.reset?.();
}
