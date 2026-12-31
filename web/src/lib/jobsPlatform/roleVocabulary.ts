export const ROLE_CATEGORIES = [
  'software',
  'frontend',
  'backend',
  'fullstack',
  'systems',
  'mobile',
  'data',
  'ml',
  'security',
  'devops',
] as const;

export type RoleCategory = (typeof ROLE_CATEGORIES)[number];

export function isRoleCategory(value: unknown): value is RoleCategory {
  return typeof value === 'string' && ROLE_CATEGORIES.includes(value as RoleCategory);
}

export function roleLabel(role: string): string {
  return role
    .split(/[-_]+/)
    .filter(Boolean)
    .map((part) => part.charAt(0).toUpperCase() + part.slice(1))
    .join(' ');
}
