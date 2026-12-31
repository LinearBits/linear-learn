import { serviceApiHttpBase } from '@/lib/network/apiServer';

export interface RemoteAppsConfigItem {
  readonly id?: string;
  readonly name?: string;
  readonly label?: string;
  readonly href?: string;
  readonly description?: string;
  readonly enabled?: boolean;
}

export interface RemoteAppsConfigResponse {
  readonly apps?: ReadonlyArray<RemoteAppsConfigItem>;
}

/** Shared cache key for Core `/api/config/apps`, scoped by Core API base URL. */
export function coreAppsQueryKey(coreBase: string = serviceApiHttpBase('core')) {
  return ['core-app-launcher-apps', coreBase] as const;
}

/** Fetches Core's launcher app catalog using the single-cookie SSO session. */
export async function fetchCoreAppsConfig(
  signal?: AbortSignal,
  coreBase: string = serviceApiHttpBase('core'),
): Promise<RemoteAppsConfigResponse | null> {
  const url = coreBase ? `${coreBase}/api/config/apps` : '/api/config/apps';
  const res = await fetch(url, {
    credentials: 'include',
    headers: { Accept: 'application/json' },
    ...(signal ? { signal } : {}),
  });
  if (!res.ok) return null;
  return (await res.json()) as RemoteAppsConfigResponse;
}
