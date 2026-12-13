// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type AlertState, planAlert } from './alertPlan';

const state = (s: Partial<AlertState>): AlertState => ({
  focused: false,
  atNewest: false,
  pushed: false,
  pushSilent: false,
  permitted: true,
  sound: true,
  ...s,
});

test('with the focus a toast, none at the newest message, and no sound', () => {
  expect(planAlert(state({ focused: true }))).toEqual({
    toast: true,
    browser: false,
    chime: false,
  });
  expect(planAlert(state({ focused: true, atNewest: true }))).toEqual({
    toast: false,
    browser: false,
    chime: false,
  });
});

test('without the focus a browser notification and the tab sounds', () => {
  expect(planAlert(state({}))).toEqual({ toast: false, browser: true, chime: true });
  expect(planAlert(state({ permitted: false }))).toEqual({
    toast: true,
    browser: false,
    chime: true,
  });
  expect(planAlert(state({ sound: false })).chime).toBe(false);
});

test('where push shows the alert, the tab sounds only when the browser shows push silently', () => {
  expect(planAlert(state({ pushed: true }))).toEqual({
    toast: false,
    browser: false,
    chime: false,
  });
  expect(planAlert(state({ pushed: true, pushSilent: true }))).toEqual({
    toast: false,
    browser: false,
    chime: true,
  });
  expect(planAlert(state({ pushed: true, pushSilent: true, sound: false })).chime).toBe(false);
});
