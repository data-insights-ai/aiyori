// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { installTrustedTypes } from './trustedTypes';

type Rules = {
  createHTML: (input: string, type?: string, sink?: string) => string | null;
  createScriptURL: (input: string) => string | null;
};

/** The default policy's rules, as the browser would hold them. */
function installed(): Rules {
  let rules: Rules | undefined;
  vi.stubGlobal('trustedTypes', {
    createPolicy: (_name: string, r: Rules) => {
      rules = r;
    },
  });
  installTrustedTypes();
  if (!rules) throw new Error('no policy');
  return rules;
}

test('a sink the policy refuses gets null, which the browser reports as a violation', () => {
  const { createHTML, createScriptURL } = installed();
  expect(createHTML('<b>x</b>', 'TrustedHTML', 'Element innerHTML')).toBeNull();
  expect(createScriptURL('https://elsewhere.example/w.js')).toBeNull();
});

test('what the page lets libraries parse and load passes', () => {
  const { createHTML, createScriptURL } = installed();
  expect(createHTML('<p>x</p>', 'TrustedHTML', 'DOMParser parseFromString')).toBe('<p>x</p>');
  expect(createHTML('&copy;', 'TrustedHTML', 'Element innerHTML')).toBe('&copy;');
  expect(createScriptURL('/assets/worker.js')).toBe(`${location.origin}/assets/worker.js`);
});

test('a library asking the policy outside a sink is refused with an exception, to use its own', () => {
  const { createHTML } = installed();
  expect(() => createHTML('<p>pasted</p>')).toThrow(TypeError);
});
