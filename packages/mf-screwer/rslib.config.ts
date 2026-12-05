import { pluginModuleFederation } from '@module-federation/rsbuild-plugin';
import { defineConfig } from '@rslib/core';

const PROD_PORT = 10320;
const PORT = Number(process.env.PORT ?? PROD_PORT);
const DIST_ROOT = PORT === PROD_PORT ? 'dist' : 'dist-dev';

export default defineConfig({
  lib: [
    {
      format: 'esm',
      syntax: ['node 18'],
      dts: true,
      output: { distPath: DIST_ROOT },
    },
    {
      format: 'mf',
      output: {
        distPath: `${DIST_ROOT}/mf`,
        // Resolve chunks dynamically from whichever origin serves mf-manifest.json.
        assetPrefix: 'auto',
      },
    },
  ],
  plugins: [
    pluginModuleFederation({
      name: 'screwer',
      exposes: { '.': './src/index.js' },
    }),
  ],
  server: { port: PORT, base: '/mf' },
});
