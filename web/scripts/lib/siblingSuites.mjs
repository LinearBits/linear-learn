import { existsSync } from 'node:fs';
import path from 'node:path';

export const SIBLING_SUITES = [
  {
    id: 'memory-language',
    title: 'Memory Language',
    repo: 'linear-memory-language',
    inRepoDir: null,
    requireEnv: 'LINEARBITS_REQUIRE_MEMORY_LANGUAGE_SOURCE',
    stubDir: 'src/lib/memory/unavailableMemoryLanguage',
    modulesDir: 'src/modules/learning/learn-memory',
    mounts: [
      {
        alias: '@memory',
        dir: 'web/apps/memory-language',
        stub: false,
        hostContract: false,
      },
      {
        alias: '@memory-platform',
        dir: 'web/memoryPlatform',
        stub: false,
        hostContract: false,
      },
    ],
    requiredDirs: ['web/apps/memory-language', 'web/memoryPlatform'],
    graphDirs: ['web/apps/memory-language', 'web/memoryPlatform', 'web/modules'],
    testDirs: ['web/apps/memory-language', 'web/memoryPlatform', 'web/modules'],
    hostSeams: [],
  },
];

export const COURSES_REPO = 'linear-courses';
export const ENCYCLOPEDIA_REPO = 'linear-encyclopedia';
export const BROWSER_EXTENSION_REPO = 'linear-browser-extension';

export function siblingRepoRoot(webRoot, repo) {
  return path.resolve(webRoot, '../..', repo);
}

export function resolveSiblingCoursesDir(repoRoot, env = process.env) {
  const configured = env.LINEARBITS_COURSES_DIR?.trim();
  const root = configured ? path.resolve(configured) : path.resolve(repoRoot, '..', COURSES_REPO);
  return existsSync(path.join(root, 'courses')) ? root : null;
}

export function resolveSiblingEncyclopediaDir(repoRoot, env = process.env) {
  const configured = env.LINEARBITS_ENCYCLOPEDIA_DIR?.trim();
  const root = configured ? path.resolve(configured) : path.resolve(repoRoot, '..', ENCYCLOPEDIA_REPO);
  return existsSync(path.join(root, 'package.json')) ? root : null;
}

export function resolveSiblingBrowserExtensionDir(repoRoot, env = process.env) {
  const configured = env.LINEARBITS_BROWSER_EXTENSION_DIR?.trim();
  const root = configured
    ? path.resolve(configured)
    : path.resolve(repoRoot, '..', BROWSER_EXTENSION_REPO);
  return existsSync(root) ? root : null;
}

export function resolveSiblingSuite(webRoot, id) {
  const spec = SIBLING_SUITES.find((item) => item.id === id);
  if (!spec) {
    throw new Error(`Unknown Learn sibling suite "${id}".`);
  }
  const repoRoot = siblingRepoRoot(webRoot, spec.repo);
  const stubRoot = path.resolve(webRoot, spec.stubDir);
  const requiredDirs = spec.requiredDirs.map((dir) => path.join(repoRoot, dir));
  const attached = requiredDirs.every((dir) => existsSync(dir));
  const mounts = spec.mounts.map((mount) => {
    const sourceDir = path.join(repoRoot, mount.dir);
    return {
      alias: mount.alias,
      stub: !attached || mount.stub,
      sourceDir,
      root: attached && !mount.stub ? sourceDir : stubRoot,
    };
  });
  return {
    ...spec,
    repoRoot,
    stubRoot,
    modulesDir: attached ? path.join(repoRoot, 'web', 'modules') : path.resolve(webRoot, spec.modulesDir),
    requiredDirs,
    graphDirs: spec.graphDirs.map((dir) => path.join(repoRoot, dir)),
    testDirs: spec.testDirs.map((dir) => path.join(repoRoot, dir)),
    hostSeams: spec.hostSeams,
    mounts,
  };
}

export function resolveSiblingSuites(webRoot) {
  return SIBLING_SUITES.map((spec) => resolveSiblingSuite(webRoot, spec.id));
}

export function isSiblingMountAttached(suites, alias) {
  return suites.some((suite) => suite.mounts.some((m) => m.alias === alias && !m.stub));
}

export function suiteMountFor(suites, specifier) {
  for (const suite of suites) {
    for (const mount of suite.mounts) {
      if (specifier === mount.alias || specifier.startsWith(`${mount.alias}/`)) {
        return {
          suite,
          mount,
          rest: specifier.slice(mount.alias.length).replace(/^\//, ''),
        };
      }
    }
  }
  return null;
}

export function missingSuiteDirs(suite, dirs = suite.requiredDirs) {
  return dirs.filter((dir) => !existsSync(dir));
}
