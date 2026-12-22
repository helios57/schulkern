import { ModuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import { OfferingType } from '../../../../gen/schulkern/epochs/v1/offerings';

/**
 * The choice *Art* of a module (UJ-14.S34, REQ-CUST-ACAD-039): empty for none, "b" for the Art that keeps the built-in label of the
 * Modulform, "l:Werkstatt" for one with an own label. A module names the Art without a time grid, so one label stands for the Arten
 * of all grids.
 */
export type ArtChoice = string;

const BUILTIN = 'b';
const LABEL = 'l:';

export interface ArtOption {
  value: ArtChoice;
  text: string;
}

export function artOf(m: { typeLabel: string; typeBuiltin: boolean }): ArtChoice {
  return m.typeBuiltin ? BUILTIN : m.typeLabel ? LABEL + m.typeLabel : '';
}

export function artFields(art: ArtChoice): { typeLabel: string; typeBuiltin: boolean } {
  return { typeLabel: art.startsWith(LABEL) ? art.slice(LABEL.length) : '', typeBuiltin: art === BUILTIN };
}

export function sameArt(a: ArtChoice, b: ArtChoice): boolean {
  return a.toLowerCase() === b.toLowerCase();
}

/** The Arten the time grids have for the Modulform, each once, by name; `builtin` is the built-in label of the Modulform. */
export function offeredArts(types: readonly OfferingType[], kind: ModuleKind, builtin: string): ArtOption[] {
  const out: ArtOption[] = [];
  for (const t of types) {
    const value = artOf({ typeLabel: t.label, typeBuiltin: !t.label });
    if (t.kind === kind && !out.some((o) => sameArt(o.value, value))) out.push({ value, text: t.label || builtin });
  }
  return out.sort((a, b) => a.text.localeCompare(b.text, 'de'));
}

/** The options of the field: an Art the school removed since stays on the module until another is chosen. */
export function artOptions(
  types: readonly OfferingType[],
  kind: ModuleKind,
  builtin: string,
  chosen: ArtChoice,
): ArtOption[] {
  const out = offeredArts(types, kind, builtin);
  if (chosen && !out.some((o) => sameArt(o.value, chosen)))
    out.push({ value: chosen, text: artFields(chosen).typeLabel || builtin });
  return out;
}
