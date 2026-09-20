/// Largo máximo del nombre visible (el backend y PostgreSQL aplican el mismo).
const maxDisplayNameLength = 40;

enum DisplayNameProblem { tooLong, invalidCharacters }

// Caracteres de control (saltos de línea, tabulaciones...) y de formato
// (invisibles, de dirección bidi).
final _forbidden = RegExp(r'[\p{Cc}\p{Cf}]', unicode: true);

/// Normaliza como el backend: recorta y colapsa los espacios.
String normalizeDisplayName(String raw) =>
    raw.trim().split(RegExp(r' +')).where((p) => p.isNotEmpty).join(' ');

/// Valida el nombre visible; vacío es válido (se usa el nombre de usuario).
DisplayNameProblem? checkDisplayName(String raw) {
  if (_forbidden.hasMatch(raw)) return DisplayNameProblem.invalidCharacters;
  if (normalizeDisplayName(raw).runes.length > maxDisplayNameLength) {
    return DisplayNameProblem.tooLong;
  }
  return null;
}
