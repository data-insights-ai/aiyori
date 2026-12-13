// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What the page shows when it could not start (a chunk of the build or
// the texts did not load): a short text in the browser's language, which
// needs no chunk, and a way to try again. Built with the DOM alone, as
// neither React nor the texts may be there.
import { type Language, browserLanguage } from '../../i18n/i18n';

const words: Record<Language, { title: string; body: string; retry: string }> = {
  en: {
    title: 'Aiyori could not start',
    body: 'Part of the app did not load. Check your connection and try again.',
    retry: 'Try again',
  },
  de: {
    title: 'Aiyori konnte nicht starten',
    body: 'Ein Teil der App wurde nicht geladen. Prüfen Sie Ihre Verbindung und versuchen Sie es erneut.',
    retry: 'Erneut versuchen',
  },
  es: {
    title: 'Aiyori no pudo iniciarse',
    body: 'Una parte de la aplicación no se cargó. Compruebe su conexión e inténtelo de nuevo.',
    retry: 'Intentar de nuevo',
  },
};

/** Replaces the page with the failure and its retry, which loads the
 * page again. */
export function showBootFailure(root: HTMLElement, preferred: readonly string[]) {
  const lng = browserLanguage(preferred) ?? 'en';
  const w = words[lng];
  document.documentElement.lang = lng;
  const main = document.createElement('main');
  main.className = 'boot-failure';
  const title = document.createElement('h1');
  title.textContent = w.title;
  const body = document.createElement('p');
  body.textContent = w.body;
  const retry = document.createElement('button');
  retry.type = 'button';
  retry.textContent = w.retry;
  retry.addEventListener('click', () => {
    location.reload();
  });
  main.append(title, body, retry);
  root.replaceChildren(main);
}
