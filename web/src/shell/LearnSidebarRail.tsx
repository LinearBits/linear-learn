import type { ReactNode } from 'react';
import { MobileDrawer } from './SidebarShell';

export interface LearnSidebarHostProps {
  readonly mobileOpen?: boolean | undefined;
  readonly onCloseMobile?: (() => void) | undefined;
  readonly mobileFooter?: ReactNode;
  readonly fallbackNavigation?: ReactNode;
  readonly learnSection?: ReactNode;
  readonly onFallbackSearch?: ((anchor?: HTMLElement | null) => void) | undefined;
  readonly defaultCollapsed?: boolean | undefined;
  readonly fallbackBehavior?: unknown;
}

export function LearnSidebarRail({
  mobileOpen = false,
  onCloseMobile,
  mobileFooter,
  fallbackNavigation,
  learnSection,
}: LearnSidebarHostProps) {
  if (mobileOpen && onCloseMobile) {
    return (
      <MobileDrawer side="left" onClose={onCloseMobile} label="Navigation">
        <div className="flex h-full min-h-0 flex-col overflow-y-auto p-3">
          {learnSection}
          {fallbackNavigation}
          {mobileFooter ? <div className="mt-auto pt-3">{mobileFooter}</div> : null}
        </div>
      </MobileDrawer>
    );
  }
  if (!learnSection) return null;
  return (
    <aside
      aria-label="Learn navigation"
      className="hidden w-64 shrink-0 flex-col overflow-y-auto border-r border-edge bg-panel/70 p-3 md:flex"
    >
      {learnSection}
    </aside>
  );
}
