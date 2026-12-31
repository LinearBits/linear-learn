import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { defineConfig } from 'vitest/config';
import viteConfig from './vite.config.ts';

const here = path.dirname(fileURLToPath(import.meta.url));

export default defineConfig((env) => {
  const resolved = typeof viteConfig === 'function' ? viteConfig({ command: 'serve', mode: env.mode }) : viteConfig;
  return {
    ...resolved,
    test: {
      environment: 'node',
      globals: true,
      testTimeout: 15_000,
      setupFiles: [path.join(here, 'test/setup.ts')],
      include: ['src/**/*.test.{ts,tsx}', 'src/**/*.spec.{ts,tsx}'],
      exclude: [
        'node_modules/**',
        'dist/**',
        'src/**/*.live.test.*',
        'src/**/*.soft.test.*',
      ],
    },
  };
});
