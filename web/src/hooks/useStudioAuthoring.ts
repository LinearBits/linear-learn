import { canOpenYouTubeStudio } from '@/lib/adminAccess';
import { coreAppHref } from '@/lib/appUrls';
import { useAuthOptional } from '@/platform/session/authContext';

/**
 * Shared articles are written in Articles admin. Preview pages only read them;
 * the authoring links appear for admins alone.
 */
export function useCanAuthorStudioContent(): boolean {
  const auth = useAuthOptional();
  return Boolean(auth && !auth.impersonating && canOpenYouTubeStudio(auth.profile ?? null));
}

/** Articles admin on Core, optionally opened on one article. Returns `null` when Core origin is unset. */
export function studioArticlesHref(slug?: string): string | null {
  const params = new URLSearchParams();
  if (slug) params.set('article', slug);
  const query = params.toString();
  return coreAppHref(`/admin/articles${query ? `?${query}` : ''}`);
}
