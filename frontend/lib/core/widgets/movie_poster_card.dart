import 'package:flutter/material.dart';

import '../theme/app_tokens.dart';
import 'poster_image.dart';

/// Póster clicable con el título debajo. El realce al pasar el mouse es sutil.
class MoviePosterCard extends StatefulWidget {
  const MoviePosterCard({
    super.key,
    required this.title,
    required this.movieId,
    required this.posterPath,
    required this.onTap,
    this.subtitle,
  });

  final String title;
  final int movieId;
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
                child: PosterImage(
                  movieId: widget.movieId,
                  posterPath: widget.posterPath,
                  elevated: true,
                  border: BorderSide(
                    color: _hovering ? AppColors.accent : AppColors.border,
                    width: _hovering ? 2 : 1,
                  ),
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
