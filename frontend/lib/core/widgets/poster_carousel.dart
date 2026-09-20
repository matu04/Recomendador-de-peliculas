import 'dart:ui' show PointerDeviceKind;

import 'package:flutter/gestures.dart';
import 'package:flutter/material.dart';

import '../../l10n/app_localizations.dart';
import '../theme/app_tokens.dart';

/// Carrusel horizontal de pósters con un ancho fijo por elemento, así admite
/// colecciones grandes sin comprimir los pósteres ni desbordar. Los elementos se
/// construyen a demanda.
///
/// - Móvil y pantallas táctiles: desplazamiento natural con el dedo.
/// - Escritorio: además se puede arrastrar con el mouse y aparecen flechas a los
///   lados (solo hacia donde aún hay contenido).
class PosterCarousel extends StatefulWidget {
  const PosterCarousel({
    super.key,
    required this.itemCount,
    required this.itemBuilder,
    this.itemWidth = 132,
    this.captionHeight = 56,
    this.spacing = AppSpacing.md,
  });

  final int itemCount;
  final IndexedWidgetBuilder itemBuilder;

  /// Ancho de cada elemento; el alto sale de la proporción 2:3 del póster más
  /// [captionHeight] para el título.
  final double itemWidth;
  final double captionHeight;
  final double spacing;

  @override
  State<PosterCarousel> createState() => _PosterCarouselState();
}

class _PosterCarouselState extends State<PosterCarousel> {
  final _controller = ScrollController();
  bool _canGoBack = false;
  bool _canGoForward = false;

  @override
  void initState() {
    super.initState();
    _controller.addListener(_updateArrows);
    WidgetsBinding.instance.addPostFrameCallback((_) => _updateArrows());
  }

  @override
  void didUpdateWidget(PosterCarousel oldWidget) {
    super.didUpdateWidget(oldWidget);
    WidgetsBinding.instance.addPostFrameCallback((_) => _updateArrows());
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  void _updateArrows() {
    if (!mounted || !_controller.hasClients) return;
    final position = _controller.position;
    final back = position.pixels > 1;
    final forward = position.pixels < position.maxScrollExtent - 1;
    if (back != _canGoBack || forward != _canGoForward) {
      setState(() {
        _canGoBack = back;
        _canGoForward = forward;
      });
    }
  }

  void _scrollBy(double direction) {
    final position = _controller.position;
    final target =
        (position.pixels + direction * position.viewportDimension * 0.8).clamp(
          0.0,
          position.maxScrollExtent,
        );
    _controller.animateTo(
      target,
      duration: const Duration(milliseconds: 300),
      curve: Curves.easeOutCubic,
    );
  }

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context);
    final height = widget.itemWidth * 3 / 2 + widget.captionHeight;
    final desktop = MediaQuery.sizeOf(context).width >= AppBreakpoints.wide;

    final list = ScrollConfiguration(
      behavior: ScrollConfiguration.of(context).copyWith(
        // Arrastrar con el mouse (en escritorio) además de tocar.
        dragDevices: {
          PointerDeviceKind.touch,
          PointerDeviceKind.mouse,
          PointerDeviceKind.trackpad,
          PointerDeviceKind.stylus,
        },
        scrollbars: false,
      ),
      child: ListView.separated(
        key: const Key('poster_carousel'),
        controller: _controller,
        scrollDirection: Axis.horizontal,
        itemCount: widget.itemCount,
        separatorBuilder: (_, _) => SizedBox(width: widget.spacing),
        itemBuilder: (context, index) => SizedBox(
          width: widget.itemWidth,
          child: widget.itemBuilder(context, index),
        ),
      ),
    );

    return SizedBox(
      height: height,
      child: Stack(
        children: [
          Positioned.fill(child: list),
          if (desktop && _canGoBack)
            Positioned(
              left: 0,
              top: 0,
              height: widget.itemWidth * 3 / 2,
              child: _Arrow(
                key: const Key('carousel_previous'),
                icon: Icons.chevron_left_rounded,
                tooltip: l10n.carouselPrevious,
                onTap: () => _scrollBy(-1),
              ),
            ),
          if (desktop && _canGoForward)
            Positioned(
              right: 0,
              top: 0,
              height: widget.itemWidth * 3 / 2,
              child: _Arrow(
                key: const Key('carousel_next'),
                icon: Icons.chevron_right_rounded,
                tooltip: l10n.carouselNext,
                onTap: () => _scrollBy(1),
              ),
            ),
        ],
      ),
    );
  }
}

class _Arrow extends StatelessWidget {
  const _Arrow({
    super.key,
    required this.icon,
    required this.tooltip,
    required this.onTap,
  });

  final IconData icon;
  final String tooltip;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    return Center(
      child: IconButton.filled(
        tooltip: tooltip,
        onPressed: onTap,
        style: IconButton.styleFrom(
          backgroundColor: AppColors.background.withValues(alpha: 0.9),
          foregroundColor: AppColors.textPrimary,
          side: const BorderSide(color: AppColors.border),
        ),
        icon: Icon(icon, size: 28),
      ),
    );
  }
}
