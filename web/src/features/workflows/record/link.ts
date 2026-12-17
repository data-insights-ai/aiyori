// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useRouter, useRouterState } from '@tanstack/react-router';

/** The workflow and run the address opens (`?workflow=…&run=…`), on a
 * channel's Workflows and the admins' overview, so a notice and a shared
 * link lead to them and Back closes them again. The pages that hold them
 * are other features' routes, which know no such search, so it is read
 * from the address as it is. */
export function useOpenedWorkflow() {
  const router = useRouter();
  const search = useRouterState({ select: (s) => s.location.searchStr });
  const params = new URLSearchParams(search);
  const go = (workflow: string | undefined, run: string | undefined) => {
    const next = new URLSearchParams(search);
    for (const [key, value] of [
      ['workflow', workflow],
      ['run', run],
    ] as const) {
      if (value) next.set(key, value);
      else next.delete(key);
    }
    const query = next.toString();
    router.history.push(`${router.state.location.pathname}${query ? `?${query}` : ''}`);
  };
  return {
    workflow: params.get('workflow') ?? undefined,
    run: params.get('run') ?? undefined,
    open: (workflow: string, run?: string) => {
      go(workflow, run);
    },
    close: () => {
      go(undefined, undefined);
    },
  };
}
