# Etapa 1: compila Flutter Web con el SDK oficial fijado a una versión exacta
# (la misma que se usa en desarrollo). Solo se usan imágenes oficiales.
FROM debian:bookworm-slim AS build

ARG FLUTTER_VERSION=3.47.5

RUN apt-get update \
    && apt-get install -y --no-install-recommends git curl ca-certificates unzip xz-utils \
    && rm -rf /var/lib/apt/lists/*

RUN git clone --depth 1 --branch ${FLUTTER_VERSION} https://github.com/flutter/flutter.git /opt/flutter
ENV PATH="/opt/flutter/bin:${PATH}"
RUN git config --global --add safe.directory /opt/flutter \
    && flutter --disable-analytics \
    && flutter precache --web

WORKDIR /app
COPY . .
RUN flutter pub get
# --no-web-resources-cdn empaqueta CanvasKit y las fuentes en vez de pedirlos
# a un CDN de Google en tiempo de ejecución.
RUN flutter build web --release --no-web-resources-cdn

# Etapa 2: nginx sirve la app y reenvía /api al backend (mismo origen, sin CORS).
FROM nginx:alpine

COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY nginx-images.conf /etc/nginx/snippets/images.conf
COPY --from=build /app/build/web /usr/share/nginx/html
