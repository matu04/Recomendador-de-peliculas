import 'package:flutter/material.dart';

import '../theme/app_tokens.dart';
import 'poster_image.dart';

/// Póster clicable con el título debajo. El realce al pasar el mouse es sutil.
class MoviePosterCard extends StatefulWidget {
  const MoviePosterCard({
    super.key,
    required this.title,
    required this.posterPath,
    required this.onTap,
    this.subtitle,
  });

  final String title;
  final String? posterPath;
  final String? subtitle;
  final VoidCallback onTap;

  @override
  State<MoviePosterCard> createState() => _MoviePosterCardState();
}

class _MoviePosterCardState extends State<MoviePosterCard> {
  bool _hovering = false;

  @override
  Widget build(BuildContext context) {
    final text = Theme.of(context).textTheme;
    return Semantics(
      button: true,
      label: widget.title,
      child: MouseRegion(
        cursor: SystemMouseCursors.click,
        onEnter: (_) => setState(() => _hovering = true),
        onExit: (_) => setState(() => _hovering = false),
        child: GestureDetector(
          onTap: widget.onTap,
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              AnimatedScale(
                scale: _hovering ? 1.03 : 1,
                duration: const Duration(milliseconds: 150),
                child: DecoratedBox(
                  decoration: BoxDecoration(
                    borderRadius: BorderRadius.circular(AppRadius.md),
                    border: Border.all(
                      color: _hovering ? AppColors.primary : AppColors.border,
                    ),
                    boxShadow: [
                      BoxShadow(
                        color: Colors.black.withValues(alpha: 0.3),
                        blurRadius: 12,
                        offset: const Offset(0, 6),
                      ),
                    ],
                  ),
                  child: PosterImage(posterPath: widget.posterPath),
                ),
              ),
              const SizedBox(height: AppSpacing.sm),
              Text(
                widget.title,
                maxLines: 2,
                overflow: TextOverflow.ellipsis,
                style: text.titleSmall,
              ),
              if (widget.subtitle != null)
                Text(widget.subtitle!, style: text.bodySmall),
            ],
          ),
        ),
      ),
    );
  }
}
