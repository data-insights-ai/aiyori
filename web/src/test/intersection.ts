// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// jsdom has no layout, so nothing scrolls into view by itself. Lists that
// load their next page when their end comes into view (AutoLoad) observe
// it with this; a test scrolls there with scrollToEnds.
import { act } from '@testing-library/react';

const observing = new Set<ManualIntersectionObserver>();

/** An IntersectionObserver that reports only when a test says so. */
export class ManualIntersectionObserver {
  private readonly targets = new Set<Element>();
  private readonly callback: IntersectionObserverCallback;
  constructor(callback: IntersectionObserverCallback) {
    this.callback = callback;
  }
  observe(target: Element) {
    this.targets.add(target);
    observing.add(this);
  }
  unobserve(target: Element) {
    this.targets.delete(target);
  }
  disconnect() {
    this.targets.clear();
    observing.delete(this);
  }
  takeRecords() {
    return [];
  }
  /** Says every observed element is in view. */
  reveal() {
    const entries = [...this.targets].map(
      (target) => ({ target, isIntersecting: true }) as IntersectionObserverEntry,
    );
    if (entries.length > 0) this.callback(entries, this as unknown as IntersectionObserver);
  }
}

/** Scrolls every observed end into view, as a reader scrolling down. */
export function scrollToEnds() {
  act(() => {
    for (const o of [...observing]) o.reveal();
  });
}
