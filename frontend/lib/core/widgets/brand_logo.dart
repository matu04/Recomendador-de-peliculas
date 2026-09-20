import 'package:flutter/material.dart';

import '../theme/app_tokens.dart';

/// Logos de Movienight. Son PNG con transparencia real: se apoyan directamente
/// sobre el fondo azul marino, sin marco ni contenedor.
///
/// - [BrandLogo.principal]: con lema, para login y registro.
/// - [BrandLogo.horizontal]: para la barra superior de escritorio.
/// - [BrandLogo.isotipo]: símbolo solo, para espacios compactos (móvil).
class BrandLogo extends StatelessWidget {
  const BrandLogo.principal({super.key, required this.height})
    : _asset = 'assets/brand/LogoPrincipal.png';

  const BrandLogo.horizontal({super.key, required this.height})
    : _asset = 'assets/brand/LogoHorizontal.png';

  const BrandLogo.isotipo({super.key, required this.height})
    : _asset = 'assets/brand/Isotipo.png';

  final String _asset;
  final double height;

  @override
  Widget build(BuildContext context) {
    return Image.asset(
      _asset,
      height: height,
      fit: BoxFit.contain,
      filterQuality: FilterQuality.high,
      semanticLabel: 'Movienight',
      // Si el recurso no carga, la marca no desaparece: queda el nombre en texto.
      errorBuilder: (context, error, stack) => SizedBox(
        height: height,
        child: Center(
          child: Text(
            'Movienight',
            style: Theme.of(context).textTheme.titleLarge
                ?.copyWith(color: AppColors.cream),
          ),
        ),
      ),
    );
  }
}
