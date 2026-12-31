import { preloadableLazy } from './preloadableLazy';

export type { LearnSidebarHostProps } from './LearnSidebarRail';

/** Learn's navigation rail & mobile drawer (isolated from ERP). */
export const ErpSidebarHost = preloadableLazy(() =>
  import('./LearnSidebarRail').then((m) => m.LearnSidebarRail),
);

/** Learn's own sidebar body, mounted inside the Learn navigation rail. */
export const AppSidebarLearnSections = preloadableLazy(() =>
  import('./chrome/AppSidebarLearnSections').then((m) => m.AppSidebarLearnSections),
);

/** Preload Learn sidebar sections ahead of opening the drawer. */
export function preloadSidebarDrawer({ learn }: { learn: boolean }): void {
  if (learn) void AppSidebarLearnSections.preload().catch(() => undefined);
}
