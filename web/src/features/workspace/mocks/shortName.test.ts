// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { shortName } from './shortName';

// The same cases as TestAHomeScreenNameIsCutAtAWord in
// internal/identity/pictures/appicons_internal_test.go.
test.each([
  ['Acme', 'Acme'],
  ['Twelve chars', 'Twelve chars'],
  ['Data Insights GmbH', 'Data'],
  ['Acme Corp, Vienna', 'Acme Corp'],
  ['Forschungsgemeinschaft Wien', 'Forschungsg…'],
  ['Ünïcödé Wörkspäcé für alle', 'Ünïcödé'],
  ['Österreichischebundesbahnen', 'Österreichi…'],
  ['😀😀😀😀😀😀😀😀😀😀😀😀😀', '😀😀😀😀😀😀😀😀😀😀😀…'],
])('a home screen shows %s as %s', (name, short) => {
  expect(shortName(name)).toBe(short);
});
