/// Sesión autenticada. [username] es el nombre con el que se inició sesión: el
/// backend no lo devuelve en el login, y el JWT solo lleva el id del usuario.
class Session {
  const Session({
    required this.token,
    required this.expiresAt,
    required this.username,
  });

  final String token;
  final DateTime expiresAt;
  final String username;

  bool get isExpired => !DateTime.now().isBefore(expiresAt);
}
