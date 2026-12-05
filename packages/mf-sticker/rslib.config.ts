import { pluginModuleFederation } from '@module-federation/rsbuild-plugin';
import { defineConfig } from '@rslib/core';

const PROD_PORT = 10321;
const PORT = Number(process.env.PORT ?? PROD_PORT);
const DIST_ROOT = PORT === PROD_PORT ? 'dist' : 'dist-dev';

export default defineConfig({
  lib: [
    {
      format: 'mf',
      output: {
        distPath: `./${DIST_ROOT}/mf`,
        assetPrefix: 'auto',
      },
      plugins: [
        pluginModuleFederation(
          {
            name: 'sticker',
            exposes: { '.': './src/index.js' },
            shared: {
              preact: { singleton: true, eager: true, requiredVersion: '^10.27.1' },
              // preact/compat versions independently (4.x), so requiredVersion MUST be false
              // to prevent split hook registries across Module Federation boundaries.
              'preact/compat': { singleton: true, eager: true, requiredVersion: false },
            },
          },
          {},
        ),
      ],
    },
  ],
  output: { target: 'web' },
  server: { port: PORT, base: '/mf' },
});
