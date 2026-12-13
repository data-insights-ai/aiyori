// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The page's Trusted Types default policy. The served policy
// (deploy/web/Caddyfile) requires Trusted Types for scripts, so every
// string a sink would run or parse as code passes this policy first. The
// app writes no HTML of its own; what reaches here is libraries':
//
// - Script URLs: the crypto and pdf.js workers and the app worker
//   (/sw.js), all files of the build on the page's origin. Any other
//   origin is refused.
// - HTML parsed by DOMParser, which runs nothing: TipTap reads inserted
//   text that way (an emoji from the picker).
// - One character reference written into a detached element, which is
//   how micromark (react-markdown) decodes `&copy;` in a browser.
//
// ProseMirror's clipboard brings its own policy (ProseMirrorClipboard),
// which the served policy names too. Everything else, an HTML string
// assigned to innerHTML above all, is refused and reported as a
// violation: the policy answers null, on which the browser reports it
// (a securitypolicyviolation event) and blocks it. A policy that threw
// would block it unreported.

/** The part of the Trusted Types API this file uses (no TypeScript lib
 * declares it yet). */
interface PolicyFactory {
  createPolicy: (
    name: string,
    rules: {
      createHTML?: (input: string, type?: string, sink?: string) => string | null;
      createScriptURL?: (input: string) => string | null;
    },
  ) => unknown;
}

const characterReference = /^&#?[0-9A-Za-z]{1,32};$/;

/** A script URL the page may load: one of its own origin; null refuses
 * any other. */
function sameOriginScript(input: string, origin: string): string | null {
  const url = URL.parse(input, origin);
  return url?.origin === origin ? url.href : null;
}

/** HTML the page lets a library parse: into an inert document, or a single
 * character reference; null refuses the rest. A library that asks the
 * policy itself, outside a sink, is refused with an exception, on which
 * it takes a policy of its own (ProseMirror's clipboard does); a null
 * would hand it an empty TrustedHTML instead. */
function inertHTML(input: string, sink: string | undefined): string | null {
  if (sink === undefined) throw new TypeError('HTML refused outside a sink');
  if (sink === 'DOMParser parseFromString') return input;
  if (sink === 'Element innerHTML' && characterReference.test(input)) return input;
  return null;
}

/** Installs the default policy, once, before anything loads a script. A
 * browser without Trusted Types needs none. */
export function installTrustedTypes(): void {
  const factory = (window as { trustedTypes?: PolicyFactory }).trustedTypes;
  if (!factory) return;
  const origin = window.location.origin;
  factory.createPolicy('default', {
    createScriptURL: (input) => sameOriginScript(input, origin),
    createHTML: (input, _type, sink) => inertHTML(input, sink),
  });
}
