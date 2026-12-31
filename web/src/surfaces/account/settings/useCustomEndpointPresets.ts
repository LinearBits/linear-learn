import { useQuery } from '@tanstack/react-query';
import {
  DEFAULT_CUSTOM_ENDPOINT_PRESETS,
  getIntegrationCatalog,
  type CustomEndpointPreset,
} from '@/platform/api/profileIntegrationsApi';
import { useAppRuntime } from '@/lib/runtime/RuntimeContext';

export const INTEGRATION_CATALOG_QUERY_KEY = ['integrations', 'catalog'] as const;

/**
 * Loads server-declared custom OpenAI-compatible endpoint presets once and
 * caches them on the shared query client, keeping the built-in defaults only
 * as an offline/error fallback.
 */
export function useCustomEndpointPresets(enabled: boolean): readonly CustomEndpointPreset[] {
  const runtime = useAppRuntime();
  const { data } = useQuery(
    {
      queryKey: INTEGRATION_CATALOG_QUERY_KEY,
      enabled,
      staleTime: 5 * 60_000,
      queryFn: async () => {
        const catalog = await getIntegrationCatalog();
        if (!catalog || !Array.isArray(catalog.customPresets) || !catalog.customPresets.length) {
          return null;
        }
        return catalog.customPresets;
      },
    },
    runtime.queryClient,
  );
  return data ?? DEFAULT_CUSTOM_ENDPOINT_PRESETS;
}
