// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

import { defineConfig } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';

// The fixture HTML lives outside the frontend, so use the application's
// compiler options, Tailwind processing and bundled fonts explicitly.
export default defineConfig({
  plugins: [svelte({ configFile: import.meta.dirname + '/svelte.config.js' })],
  publicDir: import.meta.dirname + '/public',
  css: { postcss: import.meta.dirname },
});
