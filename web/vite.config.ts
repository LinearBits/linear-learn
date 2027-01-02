import { createReadStream, existsSync, realpathSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { defineConfig, loadEnv, type PluginOption, type UserConfig } from 'vite';
import react from '@vitejs/plugin-react';
import { VitePWA } from 'vite-plugin-pwa';
import { memoryLanguagePath } from './scripts/lib/memoryLanguage.mjs';
import { codeRunnerDisabled } from './scripts/productionServer.mjs';
import { articleCoverUploadPlugin } from './scripts/viteArticleCoverUpload.mts';
import {
  codeRunnerProxyPlugin,
  loadPistonLinodeState,
  shouldEnableCodeRunnerProxy,
} from './scripts/viteCodeRunnerProxy.mts';
import { localCodeRunnerPlugin } from './scripts/viteLocalCodeRunner.mts';
import {
  isSiblingMountAttached,
  resolveSiblingCoursesDir,
  resolveSiblingEncyclopediaDir,
  resolveSiblingSuites,
  suiteMountFor,
} from './scripts/lib/siblingSuites.mjs';
import { MAX_PRECACHE_BYTES, MAX_PRECACHE_FILES } from './scripts/lib/pwaBudget.mjs';
import {
  isPwaHashedMedia,
  isPwaLazyAsset,
  isPwaPublicMedia,
  isPwaSpaNavigation,
} from './scripts/pwaNavigation.mts';

const here = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(here, '..');
const workspaceRoot = path.resolve(repoRoot, '..');
const linearBitsRoot = path.join(workspaceRoot, 'linear-bits');

const resolveExisting = (target: string) => (existsSync(target) ? realpathSync(target) : target);
const pkgOrInstalled = (rel: string, pkgName: string) => {
  const fromBits = path.join(linearBitsRoot, rel);
  return existsSync(fromBits) ? resolveExisting(fromBits) : path.join(here, 'node_modules', pkgName);
};

const SIBLING_SUITES = resolveSiblingSuites(here);
const SUITE_ALIASES: Record<string, string> = {};
for (const suite of SIBLING_SUITES) {
  for (const mount of suite.mounts) {
    SUITE_ALIASES[mount.alias] = mount.root;
  }
}
const MEMORY_LANGUAGE_ATTACHED = isSiblingMountAttached(SIBLING_SUITES, '@memory');

const ANIM_RUNTIME_SRC = pkgOrInstalled('packages/anim-runtime/src', '@linear-anim/runtime/src');
const ANIM_ANIMATIONS_PKG = pkgOrInstalled('packages/anim-animations', '@linear-anim/animations');
const ANIM_ANIMATIONS_SRC = path.join(ANIM_ANIMATIONS_PKG, 'src');
const SDK_ROOT = pkgOrInstalled('packages/sdk/src', '@linearbits/sdk');
const DESIGN_ROOT = pkgOrInstalled('packages/design/src', '@linearbits/design');
const SHARED_ROOT = pkgOrInstalled('packages/shared/src', '@linearbits/shared');
const SHELL_KIT_ROOT = pkgOrInstalled('packages/shell-kit/src', '@linearbits/shell-kit');
const REALTIME_ROOT = pkgOrInstalled('packages/realtime/src', '@linearbits/realtime');
const ROOMS_3D_ROOT = pkgOrInstalled('packages/rooms-3d/src', '@linearbits/rooms-3d');
const BLOCK_EDITOR_ROOT = pkgOrInstalled('packages/block-editor/src', '@linearbits/block-editor');
const CODE_PUZZLE_ROOT = pkgOrInstalled('packages/code-puzzle/src', '@linearbits/code-puzzle');
const DRAFT_EDITOR_ROOT = pkgOrInstalled('packages/draft-editor/src', '@linearbits/draft-editor');
const TYPEALONG_ROOT = pkgOrInstalled('packages/typealong/src', '@linearbits/typealong');
const RECORDING_TOOLS_ROOT = pkgOrInstalled('packages/recording-tools/src', '@linearbits/recording-tools');

const EXT_ANIMATION_HUB_ROOT = path.join(repoRoot, 'extensions/animation-hub/src');
const EXT_COURSE_WORKBENCH_ROOT = path.join(repoRoot, 'extensions/course-workbench/src');
const EXT_STUDY_JOURNAL_ROOT = path.join(repoRoot, 'extensions/study-journal/src');

const FS_ALLOW: string[] = [here, repoRoot, resolveExisting(repoRoot)];
for (const candidate of [
  path.join(linearBitsRoot, 'packages'),
  path.join(linearBitsRoot, 'node_modules'),
  path.join(here, 'node_modules'),
  resolveSiblingCoursesDir(repoRoot),
  resolveSiblingEncyclopediaDir(repoRoot),
  ...SIBLING_SUITES.map((s) => s.repoRoot),
]) {
  if (candidate && existsSync(candidate)) {
    FS_ALLOW.push(candidate, resolveExisting(candidate));
  }
}

const isEnabled = (value: string | undefined) => value === '1' || value === 'true';

export default defineConfig(({ command, mode }): UserConfig => {
  const fileEnv = loadEnv(mode, here, '');
  const env = {
    ...process.env,
    ...(codeRunnerDisabled(fileEnv) ? {} : loadPistonLinodeState(repoRoot)),
    ...fileEnv,
  };
  const routerBase = (env.VITE_LEARN_ROUTER_BASE ?? '').trim().replace(/\/+$/, '');
  const basePath = routerBase === '/learn' ? '/learn/' : '/';
  const pwaScope = basePath;
  const apiTarget = env.VITE_LEARN_API_URL?.trim() || 'http://127.0.0.1:8072';
  const coreTarget = env.VITE_CORE_API_URL?.trim() || 'http://127.0.0.1:8070';
  const runnerEnabled = !codeRunnerDisabled(env);
  const localCodeRunner = runnerEnabled && isEnabled(env.VITE_LOCAL_CODE_RUNNER);
  const remoteCodeRunner = runnerEnabled && !env.VITEST && shouldEnableCodeRunnerProxy(env);

  const shellFiles = new Set<string>();
  const plugins: PluginOption[] = [
    {
      name: 'linearlearn-precache-shell',
      apply: 'build',
      enforce: 'post',
      generateBundle(_, bundle) {
        shellFiles.clear();
        const visit = (name: string) => {
          const chunk = bundle[name];
          if (shellFiles.has(name) || chunk?.type !== 'chunk') return;
          shellFiles.add(name);
          for (const css of chunk.viteMetadata?.importedCss ?? []) shellFiles.add(css);
          for (const dependency of chunk.imports) visit(dependency);
        };
        for (const output of Object.values(bundle)) {
          if (output.type === 'chunk' && output.isEntry) visit(output.fileName);
        }
      },
    },
    {
      name: 'linearlearn-sibling-host-deps',
      enforce: 'pre',
      resolveId(source, importer, options) {
        if (!importer) return null;
        const cleanImporter = importer.split('?')[0] ?? '';
        if (cleanImporter.startsWith(here + path.sep)) return null;
        if (
          source.startsWith('.') ||
          source.startsWith('/') ||
          source.startsWith('\0') ||
          source.startsWith('virtual:') ||
          source.startsWith('node:') ||
          source.startsWith('@/') ||
          suiteMountFor(SIBLING_SUITES, source) !== null ||
          source.startsWith('@linearbits/') ||
          source.startsWith('@linear-anim/')
        ) {
          return null;
        }
        return this.resolve(source, path.join(here, 'package.json'), {
          ...options,
          skipSelf: true,
        });
      },
    },
    {
      name: 'memory-language-scene-previews',
      configureServer(server) {
        const previews = memoryLanguagePath('assets', 'memory-scene-previews');
        server.middlewares.use('/assets/memory-scene-previews/', (request, response, next) => {
          const name = new URL(request.url ?? '/', 'http://localhost').pathname.slice(1);
          const file = path.join(previews, name);
          if (!/^[a-z0-9][a-z0-9.-]*\.png$/.test(name) || !existsSync(file)) return next();
          response.setHeader('Content-Type', 'image/png');
          createReadStream(file).pipe(response);
        });
      },
    },
    react(),
    localCodeRunnerPlugin(localCodeRunner),
    codeRunnerProxyPlugin(
      env,
      localCodeRunner ? 'local' : remoteCodeRunner ? 'proxy' : undefined,
    ),
    articleCoverUploadPlugin(),
    ...VitePWA({
      registerType: 'prompt',
      manifest: false,
      scope: pwaScope,
      workbox: {
        inlineWorkboxRuntime: true,
        globPatterns: [
          'index.html',
          'manifest.webmanifest',
          'favicon.{ico,svg}',
          'apple-touch-icon.png',
          'assets/{apple-touch-icon,favicon-192}.png',
          'assets/*.{js,css}',
        ],
        manifestTransforms: [
          (entries) => {
            const manifest = entries.filter(
              ({ url }) => !/\.(js|css)$/.test(url) || shellFiles.has(url),
            );
            const urls = new Set(manifest.map(({ url }) => url));
            const missing = ['index.html', 'manifest.webmanifest', ...shellFiles].filter(
              (url) => !urls.has(url),
            );
            if (!shellFiles.size || missing.length) {
              throw new Error(`Incomplete Learn offline shell: ${missing.join(', ')}`);
            }
            const bytes = manifest.reduce((sum, file) => sum + file.size, 0);
            if (manifest.length > MAX_PRECACHE_FILES || bytes > MAX_PRECACHE_BYTES) {
              throw new Error(
                `Learn precache exceeds its budget: ${manifest.length} files, ${bytes} bytes`,
              );
            }
            return { manifest, warnings: [] };
          },
        ],
        maximumFileSizeToCacheInBytes: 8_000_000,
        navigateFallback: null,
        cleanupOutdatedCaches: true,
        clientsClaim: true,
        runtimeCaching: [
          {
            urlPattern: isPwaSpaNavigation,
            handler: 'NetworkOnly',
            options: { precacheFallback: { fallbackURL: `${pwaScope}index.html` } },
          },
          {
            urlPattern: isPwaLazyAsset,
            handler: 'NetworkFirst',
            options: {
              cacheName: 'linear-learn-lazy-assets-v2',
              networkTimeoutSeconds: 12,
              cacheableResponse: { statuses: [200] },
              expiration: { maxEntries: 400, maxAgeSeconds: 14 * 86400 },
            },
          },
          {
            urlPattern: isPwaHashedMedia,
            handler: 'CacheFirst',
            options: {
              cacheName: 'linear-learn-media-v2',
              cacheableResponse: { statuses: [200] },
              expiration: { maxEntries: 100, maxAgeSeconds: 60 * 86400 },
            },
          },
          {
            urlPattern: isPwaPublicMedia,
            handler: 'StaleWhileRevalidate',
            options: {
              cacheName: 'linear-learn-public-media-v2',
              cacheableResponse: { statuses: [200] },
              expiration: { maxEntries: 200, maxAgeSeconds: 14 * 86400 },
            },
          },
        ],
      },
    }),
  ];

  const coursesDir = resolveSiblingCoursesDir(repoRoot, env);
  void coursesDir;

  return {
    root: here,
    base: basePath,
    define: env.VITEST
      ? {}
      : {
          'import.meta.env.VITE_MEMORY_LANGUAGE_ATTACHED': JSON.stringify(
            String(MEMORY_LANGUAGE_ATTACHED),
          ),
          'import.meta.env.VITE_LEARN_ROUTER_BASE': JSON.stringify(routerBase),
        },
    plugins,
    optimizeDeps: {
      exclude: [
        '@linearbits/course-go/toolkit',
        '@linearbits/course-java/toolkit',
        '@linearbits/course-math/toolkit',
        '@linearbits/course-python/toolkit',
        '@linearbits/encyclopedia',
        '@linearbits/encyclopedia/comparisons',
        '@linearbits/encyclopedia/guides',
        '@linearbits/encyclopedia/stacks',
        '@linearbits/recording-tools',
        '@linearbits/block-editor',
        '@linearbits/code-puzzle/ReassemblePane',
        '@linearbits/code-puzzle/codeRenderer',
        '@linearbits/rooms-3d/rooms',
        '@linearbits/shared',
        '@linearbits/sdk/ui',
        '@replit/codemirror-vim',
        '@duckdb/duckdb-wasm',
        'echarts/core',
        'echarts/charts',
        'echarts/components',
        'echarts/renderers',
        'exceljs',
        'uplot',
      ],
    },
    resolve: {
      alias: [
        ...Object.entries(SUITE_ALIASES).map(([find, replacement]) => ({ find, replacement })),
        ...(command === 'build'
          ? [
              {
                find: '@/content/problemBriefs',
                replacement: path.join(here, 'src/content/runtimeProblemBriefs.ts'),
              },
            ]
          : []),
        {
          find: '@linearbits/ext-animation-hub/AnimationHub',
          replacement: path.join(EXT_ANIMATION_HUB_ROOT, 'AnimationHub.tsx'),
        },
        { find: /^@linearbits\/ext-animation-hub$/, replacement: path.join(EXT_ANIMATION_HUB_ROOT, 'module.ts') },
        { find: '@linearbits/ext-animation-hub/', replacement: `${EXT_ANIMATION_HUB_ROOT}/` },
        { find: /^@linearbits\/ext-course-workbench$/, replacement: path.join(EXT_COURSE_WORKBENCH_ROOT, 'module.ts') },
        { find: '@linearbits/ext-course-workbench/', replacement: `${EXT_COURSE_WORKBENCH_ROOT}/` },
        { find: /^@linearbits\/ext-study-journal$/, replacement: path.join(EXT_STUDY_JOURNAL_ROOT, 'module.ts') },
        { find: '@linearbits/ext-study-journal/', replacement: `${EXT_STUDY_JOURNAL_ROOT}/` },
        { find: '@', replacement: path.join(here, 'src') },
        { find: /^@linearbits\/design$/, replacement: path.join(DESIGN_ROOT, 'index.ts') },
        { find: '@linearbits/design/', replacement: `${DESIGN_ROOT}/` },
        { find: /^@linearbits\/shared$/, replacement: path.join(SHARED_ROOT, 'index.ts') },
        { find: '@linearbits/shared/', replacement: `${SHARED_ROOT}/` },
        { find: /^@linearbits\/shell-kit$/, replacement: path.join(SHELL_KIT_ROOT, 'index.ts') },
        { find: '@linearbits/shell-kit/', replacement: `${SHELL_KIT_ROOT}/` },
        { find: /^@linearbits\/realtime$/, replacement: path.join(REALTIME_ROOT, 'index.ts') },
        { find: '@linearbits/realtime/', replacement: `${REALTIME_ROOT}/` },
        { find: /^@linearbits\/rooms-3d$/, replacement: path.join(ROOMS_3D_ROOT, 'index.ts') },
        { find: '@linearbits/rooms-3d/', replacement: `${ROOMS_3D_ROOT}/` },
        { find: /^@linearbits\/block-editor$/, replacement: path.join(BLOCK_EDITOR_ROOT, 'index.ts') },
        { find: '@linearbits/block-editor/', replacement: `${BLOCK_EDITOR_ROOT}/` },
        { find: /^@linearbits\/code-puzzle$/, replacement: path.join(CODE_PUZZLE_ROOT, 'index.ts') },
        { find: '@linearbits/code-puzzle/', replacement: `${CODE_PUZZLE_ROOT}/` },
        { find: /^@linearbits\/draft-editor$/, replacement: path.join(DRAFT_EDITOR_ROOT, 'index.ts') },
        { find: '@linearbits/draft-editor/', replacement: `${DRAFT_EDITOR_ROOT}/` },
        { find: /^@linearbits\/typealong$/, replacement: path.join(TYPEALONG_ROOT, 'index.ts') },
        { find: '@linearbits/typealong/', replacement: `${TYPEALONG_ROOT}/` },
        { find: /^@linearbits\/recording-tools$/, replacement: path.join(RECORDING_TOOLS_ROOT, 'index.ts') },
        { find: '@linearbits/recording-tools/', replacement: `${RECORDING_TOOLS_ROOT}/` },
        { find: '@linearbits/sdk/plugin/testing', replacement: path.join(SDK_ROOT, 'plugin/testing.ts') },
        { find: '@linearbits/sdk/plugin', replacement: path.join(SDK_ROOT, 'plugin/index.ts') },
        { find: '@linearbits/sdk/course-authoring', replacement: path.join(SDK_ROOT, 'plugin/courseAuthoring.ts') },
        { find: '@linearbits/sdk/course-toolkit', replacement: path.join(SDK_ROOT, 'plugin/courseToolkit.ts') },
        { find: '@linearbits/sdk/course-practice', replacement: path.join(SDK_ROOT, 'plugin/course-practice.ts') },
        { find: '@linearbits/sdk/micro-coding-authoring', replacement: path.join(SDK_ROOT, 'plugin/microCodingAuthoring.ts') },
        { find: '@linearbits/sdk/addon', replacement: path.join(SDK_ROOT, 'addon.ts') },
        { find: '@linearbits/sdk/ui', replacement: path.join(SDK_ROOT, 'ui.ts') },
        { find: '@linearbits/sdk/testing', replacement: path.join(SDK_ROOT, 'testing.ts') },
        { find: /^@linearbits\/sdk$/, replacement: path.join(SDK_ROOT, 'index.ts') },
        { find: '@linearbits/sdk/', replacement: `${SDK_ROOT}/` },
        { find: '@linearbits/runtime/core/types', replacement: path.join(ANIM_RUNTIME_SRC, 'core/types.ts') },
        { find: '@linearbits/runtime/core/effectTypes', replacement: path.join(ANIM_RUNTIME_SRC, 'core/effectTypes.ts') },
        { find: '@linearbits/runtime/core/usePlayer', replacement: path.join(ANIM_RUNTIME_SRC, 'core/usePlayer.ts') },
        { find: '@linearbits/runtime/core/recordFrames', replacement: path.join(ANIM_RUNTIME_SRC, 'core/recordFrames.ts') },
        { find: '@linearbits/runtime/core/retainedBytes', replacement: path.join(ANIM_RUNTIME_SRC, 'core/retainedBytes.ts') },
        { find: '@linearbits/runtime/board', replacement: path.join(ANIM_RUNTIME_SRC, 'board/index.ts') },
        { find: '@linearbits/runtime/viz', replacement: path.join(ANIM_RUNTIME_SRC, 'viz/index.ts') },
        { find: '@linearbits/runtime/effects', replacement: path.join(ANIM_RUNTIME_SRC, 'effects/index.ts') },
        { find: '@linearbits/runtime/loader', replacement: path.join(ANIM_RUNTIME_SRC, 'loader.ts') },
        { find: /^@linearbits\/runtime$/, replacement: path.join(ANIM_RUNTIME_SRC, 'index.ts') },
        { find: '@linearbits/runtime/', replacement: `${ANIM_RUNTIME_SRC}/` },
        { find: '@linear-anim/runtime/core/types', replacement: path.join(ANIM_RUNTIME_SRC, 'core/types.ts') },
        { find: '@linear-anim/runtime/core/effectTypes', replacement: path.join(ANIM_RUNTIME_SRC, 'core/effectTypes.ts') },
        { find: '@linear-anim/runtime/core/usePlayer', replacement: path.join(ANIM_RUNTIME_SRC, 'core/usePlayer.ts') },
        { find: '@linear-anim/runtime/core/recordFrames', replacement: path.join(ANIM_RUNTIME_SRC, 'core/recordFrames.ts') },
        { find: '@linear-anim/runtime/core/retainedBytes', replacement: path.join(ANIM_RUNTIME_SRC, 'core/retainedBytes.ts') },
        { find: '@linear-anim/runtime/board', replacement: path.join(ANIM_RUNTIME_SRC, 'board/index.ts') },
        { find: '@linear-anim/runtime/loader', replacement: path.join(ANIM_RUNTIME_SRC, 'loader.ts') },
        { find: /^@linear-anim\/runtime$/, replacement: path.join(ANIM_RUNTIME_SRC, 'index.ts') },
        { find: '@linear-anim/runtime/', replacement: `${ANIM_RUNTIME_SRC}/` },
        { find: '@linear-anim/animations/src', replacement: ANIM_ANIMATIONS_SRC },
        { find: '@linear-anim/animations/authoring', replacement: path.join(ANIM_ANIMATIONS_SRC, 'entry.ts') },
        { find: '@linear-anim/animations/manifest.json', replacement: path.join(ANIM_ANIMATIONS_PKG, 'manifest.json') },
        { find: '@linear-anim/animations/problemVariants.json', replacement: path.join(ANIM_ANIMATIONS_PKG, 'problemVariants.json') },
        {
          find: /^@linear-anim\/animations$/,
          replacement: path.join(ANIM_ANIMATIONS_SRC, command === 'build' ? 'publicEntry.ts' : 'entry.ts'),
        },
        { find: '@linear-anim/animations/', replacement: `${ANIM_ANIMATIONS_PKG}/` },
      ],
      dedupe: ['react', 'react-dom', 'react-router-dom', '@tanstack/react-query', '@linear-anim/runtime'],
    },
    server: {
      port: Number(env.PORT) || 5174,
      strictPort: true,
      host: process.env.VITE_LAN_DEV === '1' ? true : '127.0.0.1',
      fs: { allow: FS_ALLOW },
      proxy: {
        // Core-owned routes (matched before `/api` fallback to Learn).
        '/api/auth': { target: coreTarget, changeOrigin: false },
        '/api/billing': { target: coreTarget, changeOrigin: false },
        '/api/config': { target: coreTarget, changeOrigin: false },
        '/api/profiles': { target: coreTarget, changeOrigin: false },
        '/api/integrations': { target: coreTarget, changeOrigin: false },
        '/api/engagement': { target: coreTarget, changeOrigin: false },
        '/api/analytics': { target: coreTarget, changeOrigin: false },
        '/api/notifications': { target: coreTarget, changeOrigin: false },
        '/api/search': { target: coreTarget, changeOrigin: false },
        '/api/referrals': { target: coreTarget, changeOrigin: false },
        '/api/calendly': { target: coreTarget, changeOrigin: false },
        '/api/people': { target: coreTarget, changeOrigin: false },
        '/api/comps': { target: coreTarget, changeOrigin: false },
        '/api/feedback': { target: coreTarget, changeOrigin: false },
        '/api/extension-storage': { target: coreTarget, changeOrigin: false },
        '/api/erp': { target: coreTarget, changeOrigin: false },
        '/api/jobs': { target: coreTarget, changeOrigin: false },
        '/api/mcp': { target: coreTarget, changeOrigin: false },
        // Learn owns POST /api/interviews/{id}/attest; all other /api/interviews/* live on Core.
        '^/api/interviews/[^/]+/attest(?:$|\\?)': { target: apiTarget, changeOrigin: false },
        '/api/interviews': { target: coreTarget, changeOrigin: false },
        '/new': { target: coreTarget, changeOrigin: false },
        '/collab': { target: coreTarget, changeOrigin: false, ws: true },
        '/api': { target: apiTarget, changeOrigin: false, ws: true },
        '/ws': { target: apiTarget, changeOrigin: false, ws: true },
      },
    },
    build: {
      outDir: 'dist',
      sourcemap: false,
      target: 'es2023',
      rollupOptions: {
        output: {
          codeSplitting: {
            groups: [
              {
                name: 'app-initial',
                tags: ['$initial'],
                priority: 100,
                includeDependenciesRecursively: false,
              },
              {
                name: 'common-chrome',
                test: /[\\/](?:AppearanceSyncHooks|MaintenanceBanner|GuestMigrationRetryBanner|ProductAnalyticsBridge)\.tsx$/,
                priority: 70,
              },
              {
                name: 'global-search',
                test: /[\\/]GlobalSearch\.tsx$/,
                priority: 69,
              },
            ],
          },
        },
      },
      chunkSizeWarningLimit: 2500,
    },
  };
});
