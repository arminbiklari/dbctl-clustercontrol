export type Role = 'viewer' | 'operator' | 'dba' | 'admin';

const ROLE_ORDER: Role[] = ['viewer', 'operator', 'dba', 'admin'];

export function hasRole(userRole: Role | string | undefined, required: Role): boolean {
  if (!userRole) return false;
  return ROLE_ORDER.indexOf(userRole as Role) >= ROLE_ORDER.indexOf(required);
}
