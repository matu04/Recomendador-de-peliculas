import 'package:flutter/material.dart';

import '../../l10n/app_localizations.dart';
import '../theme/app_tokens.dart';

/// Páginas que muestra la barra: números de página (base 1) y `null` donde va un
/// salto con puntos suspensivos. Siempre incluye la primera, la última y una
/// ventana de [window] páginas a cada lado de la actual; así, con muchas
/// páginas, nunca se listan decenas de números.
///
/// Ejemplo (actual 6 de 20, window 1): `1 … 5 6 7 … 20`.
List<int?> paginationItems(int current, int total, {int window = 1}) {
  if (total <= 0) return const [];
  final pages = <int>{
    1,
    total,
    for (var p = current - window; p <= current + window; p++)
      if (p >= 1 && p <= total) p,
  }.toList()..sort();

  final items = <int?>[];
  for (final (index, page) in pages.indexed) {
    if (index > 0) {
      final gap = page - pages[index - 1];
      // Un solo número omitido se muestra tal cual: "…" no ahorraría nada.
      if (gap == 2) {
        items.add(page - 1);
      } else if (gap > 2) {
        items.add(null);
      }
    }
    items.add(page);
  }
  return items;
}

/// Cantidad de páginas para [totalItems] elementos (al menos 1 si hay alguno).
int pageCount(int totalItems, int pageSize) =>
    totalItems <= 0 ? 0 : (totalItems + pageSize - 1) ~/ pageSize;

/// Los elementos de la página [page] (base 1). Si la página ya no existe (por
/// ejemplo tras quitar el último elemento de la última página) se usa la última.
List<T> pageOf<T>(List<T> items, int page, int pageSize) {
  final pages = pageCount(items.length, pageSize);
  if (pages == 0) return const [];
  final safe = page.clamp(1, pages);
  final start = (safe - 1) * pageSize;
  return items.sublist(start, (start + pageSize).clamp(0, items.length));
}

/// Paginación numérica al estilo de los buscadores: anterior, números con la
/// página activa resaltada en naranja, y siguiente. No se muestra si todo cabe
/// en una página. Las claves son `<keyPrefix>_prev`, `<keyPrefix>_next` y
/// `<keyPrefix>_page_<n>`.
class PaginationBar extends StatelessWidget {
  const PaginationBar({
    super.key,
    required this.current,
    required this.totalPages,
    required this.onChanged,
    this.keyPrefix = 'pagination',
  });

  final int current;
  final int totalPages;
  final ValueChanged<int> onChanged;
  final String keyPrefix;

  @override
  Widget build(BuildContext context) {
    if (totalPages <= 1) return const SizedBox.shrink();
    final l10n = AppLocalizations.of(context);
    return Padding(
      padding: const EdgeInsets.only(top: AppSpacing.lg),
      child: Center(
        child: Wrap(
          alignment: WrapAlignment.center,
          crossAxisAlignment: WrapCrossAlignment.center,
          spacing: AppSpacing.xs,
          runSpacing: AppSpacing.xs,
          children: [
            _PageButton(
              key: Key('${keyPrefix}_prev'),
              tooltip: l10n.paginationPrevious,
              onTap: current > 1 ? () => onChanged(current - 1) : null,
              child: const Icon(Icons.chevron_left_rounded, size: 22),
            ),
            for (final item in paginationItems(current, totalPages))
              if (item == null)
                const SizedBox(
                  width: 28,
                  child: Text('…', textAlign: TextAlign.center),
                )
              else
                _PageButton(
                  key: Key('${keyPrefix}_page_$item'),
                  tooltip: l10n.paginationPage(item),
                  selected: item == current,
                  onTap: item == current ? null : () => onChanged(item),
                  child: Text(
                    '$item',
                    style: TextStyle(
                      fontWeight: item == current
                          ? FontWeight.w800
                          : FontWeight.w500,
                    ),
                  ),
                ),
            _PageButton(
              key: Key('${keyPrefix}_next'),
              tooltip: l10n.paginationNext,
              onTap: current < totalPages ? () => onChanged(current + 1) : null,
              child: const Icon(Icons.chevron_right_rounded, size: 22),
            ),
          ],
        ),
      ),
    );
  }
}

class _PageButton extends StatelessWidget {
  const _PageButton({
    super.key,
    required this.child,
    required this.tooltip,
    required this.onTap,
    this.selected = false,
  });

  final Widget child;
  final String tooltip;
  final VoidCallback? onTap;
  final bool selected;

  @override
  Widget build(BuildContext context) {
    final enabled = onTap != null || selected;
    return Semantics(
      button: true,
      selected: selected,
      enabled: enabled,
      label: tooltip,
      child: Tooltip(
        message: tooltip,
        child: Material(
          color: selected ? AppColors.accent : Colors.transparent,
          borderRadius: BorderRadius.circular(AppRadius.md),
          child: InkWell(
            onTap: onTap,
            borderRadius: BorderRadius.circular(AppRadius.md),
            child: ConstrainedBox(
              constraints: const BoxConstraints(minWidth: 40, minHeight: 40),
              // widthFactor/heightFactor: el botón mide lo suyo; sin ellos el Center
              // ocupa todo el ancho disponible dentro del Wrap.
              child: Center(
                widthFactor: 1,
                heightFactor: 1,
                child: DefaultTextStyle.merge(
                  style: TextStyle(
                    color: selected
                        ? AppColors.onAccent
                        : (onTap == null
                              ? AppColors.textSecondary.withValues(alpha: 0.4)
                              : AppColors.textPrimary),
                  ),
                  child: IconTheme.merge(
                    data: IconThemeData(
                      color: onTap == null
                          ? AppColors.textSecondary.withValues(alpha: 0.4)
                          : AppColors.textPrimary,
                    ),
                    child: child,
                  ),
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}
