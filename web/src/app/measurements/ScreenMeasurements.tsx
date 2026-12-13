// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useMeasurementsOn } from './measurementsSwitch';
import './measurements.css';

/** How long after an event the readout follows every frame (ms): iOS
 * moves the keyboard and the visual viewport in an animation. */
const follow = 1000;

/**
 * What the screen and the page measure, live, over everything at the top
 * of the screen, while the owner of the device turned it on (five taps on
 * the version line in the You tab): for a layout bug that an emulator
 * does not show, such as the keyboard covering the composer on an iPhone.
 * It lets every touch through and stays on the device: nothing is sent.
 */
export function ScreenMeasurements() {
  return useMeasurementsOn() ? <Readout /> : null;
}

function Readout() {
  const { t } = useTranslation();
  const [lines, setLines] = useState(measure);
  const probe = useRef<HTMLDivElement>(null);
  useEffect(() => {
    let frame = 0;
    let until = 0;
    const tick = () => {
      setLines(measure(probe.current));
      frame = performance.now() < until ? requestAnimationFrame(tick) : 0;
    };
    const changed = () => {
      until = performance.now() + follow;
      if (!frame) frame = requestAnimationFrame(tick);
    };
    const viewport = window.visualViewport;
    viewport?.addEventListener('resize', changed);
    viewport?.addEventListener('scroll', changed);
    window.addEventListener('resize', changed);
    document.addEventListener('focusin', changed);
    document.addEventListener('focusout', changed);
    changed();
    return () => {
      cancelAnimationFrame(frame);
      viewport?.removeEventListener('resize', changed);
      viewport?.removeEventListener('scroll', changed);
      window.removeEventListener('resize', changed);
      document.removeEventListener('focusin', changed);
      document.removeEventListener('focusout', changed);
    };
  }, []);
  return (
    <section className="screen-measurements" aria-label={t('app.measurements.title')}>
      <div ref={probe} className="screen-measurements-probe" />
      <pre>{lines.join('\n')}</pre>
    </section>
  );
}

/** A box as its top, bottom and height, rounded. */
function rect(el: Element | null | undefined): string {
  if (!el) return '–';
  const box = el.getBoundingClientRect();
  return `${r(box.top)}–${r(box.bottom)} (${r(box.height)})`;
}

function r(n: number | undefined): string {
  return n === undefined ? '–' : String(Math.round(n * 10) / 10);
}

/** The safe-area insets as the probe's padding reads env() (measurements.css). */
function insets(probe: HTMLElement | null | undefined): string {
  if (!probe) return '–';
  const style = getComputedStyle(probe);
  const sides = [style.paddingTop, style.paddingRight, style.paddingBottom, style.paddingLeft];
  return sides.map((s) => r(parseFloat(s))).join(' ');
}

/** The iOS version the browser names, or "–" elsewhere. */
export function iosVersion(agent: string): string {
  return /OS (\d+(?:_\d+)*) like Mac OS X/.exec(agent)?.[1]?.replaceAll('_', '.') ?? '–';
}

/** The readout's lines. */
export function measure(probe?: HTMLElement | null): string[] {
  const root = document.documentElement;
  const viewport = window.visualViewport;
  const focused = document.activeElement === document.body ? null : document.activeElement;
  const standalone =
    window.matchMedia('(display-mode: standalone)').matches ||
    (navigator as { standalone?: boolean }).standalone === true;
  const composers = [...document.querySelectorAll('form.composer')].map((f) =>
    r(f.getBoundingClientRect().bottom),
  );
  return [
    `inner ${r(window.innerHeight)} outer ${r(window.outerHeight)} client ${r(root.clientHeight)} screen ${r(screen.height)}`,
    `vv h ${r(viewport?.height)} offTop ${r(viewport?.offsetTop)} pageTop ${r(viewport?.pageTop)} scrollY ${r(window.scrollY)}`,
    `safe t r b l ${insets(probe)} standalone ${String(standalone)}`,
    `data-keyboard ${String(root.hasAttribute('data-keyboard'))} --di-keyboard-inset ${root.style.getPropertyValue('--di-keyboard-inset') || '–'}`,
    `--di-visible-top ${root.style.getPropertyValue('--di-visible-top') || '–'} --di-visible-height ${root.style.getPropertyValue('--di-visible-height') || '–'}`,
    `.phone-app ${rect(document.querySelector('.phone-app'))}`,
    `focus ${focused ? focused.tagName.toLowerCase() : '–'} ${rect(focused)}`,
    `composer bottom ${composers.join(' ') || '–'}`,
    `iOS ${iosVersion(navigator.userAgent)}`,
  ];
}
