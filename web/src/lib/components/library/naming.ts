// Naming folders in place in the Library table.

/**
 * The name a new folder starts with: base, or base numbered from 2 when a
 * folder beside it already has that name. Names clash ignoring case, as on
 * the Host.
 */
export function freeName(base: string, siblings: string[]): string {
  const taken = new Set(siblings.map((s) => s.toLowerCase()));
  let name = base;
  for (let n = 2; taken.has(name.toLowerCase()); n++) name = `${base} ${n}`;
  return name;
}
