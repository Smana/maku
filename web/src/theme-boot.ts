// SPDX-License-Identifier: Apache-2.0

// /assets/theme.js: a small script of this origin (the CSP allows no inline one) that index.html loads
// before the stylesheet, so the first paint is already in the reader's theme. It also gives the account
// pages a choice made before they read one.

import { applyTheme, readStoredMode, tellServer } from "./theme";

const mode = readStoredMode();
applyTheme(mode);
tellServer(mode);
