// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The design system's dark sheet applies under [data-theme="dark"], which
// its ThemeProvider sets in the web app. This static page has no React, so
// this sets it from the device's setting before the first paint. Without
// script the page stays light (index.html), which reads in every setting.
const dark = window.matchMedia('(prefers-color-scheme: dark)');
const apply = () => {
  document.documentElement.dataset.theme = dark.matches ? 'dark' : 'light';
};
apply();
dark.addEventListener('change', apply);
