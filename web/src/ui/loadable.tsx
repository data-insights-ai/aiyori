// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type ComponentType, type LazyExoticComponent, lazy } from 'react';

/** A component in a chunk of its own: `Lazy` renders it under a Suspense,
 * `load` fetches it ahead (tests await it once, so it shows at once as it
 * does in the app after the first time). */
export interface Loadable<P extends object> {
  Lazy: LazyExoticComponent<ComponentType<P>>;
  load: () => Promise<void>;
}

/** Splits a large part (the message editor, the Markdown renderer) off the
 * first load. Once loaded, `Lazy` resolves at once (a thenable that calls
 * back before lazy() looks) instead of showing the fallback for a moment. */
export function loadable<P extends object>(importer: () => Promise<ComponentType<P>>): Loadable<P> {
  let loaded: ComponentType<P> | undefined;
  let loading: Promise<void> | undefined;
  const load = () => {
    // A failed fetch (offline, a deploy in between) is not kept, so a later
    // preload, or the first render after it, tries again; once Lazy itself
    // has failed, React keeps that failure for the page.
    loading ??= importer().then(
      (component) => {
        loaded = component;
      },
      (error: unknown) => {
        loading = undefined;
        throw error;
      },
    );
    return loading;
  };
  const Lazy = lazy(() => {
    const now = loaded;
    if (now) {
      return {
        then: (resolve: (m: { default: ComponentType<P> }) => void) => {
          resolve({ default: now });
        },
      } as unknown as Promise<{ default: ComponentType<P> }>;
    }
    return load().then(() => ({ default: loaded as ComponentType<P> }));
  });
  return { Lazy, load };
}
