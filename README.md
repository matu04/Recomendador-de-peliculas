# Prueba Técnica de Instant

Sistema de recomendación de películas que permitirá registrarse, explorar
películas, indicar likes y solicitar recomendaciones personalizadas procesadas
de forma asíncrona.

Monorepo con backend Go modular (API y worker) y frontend Flutter para
Web/iOS/Android. La arquitectura prevé PostgreSQL como fuente de verdad,
Redis como cola de trabajo, TMDB como catálogo y Groq para generar recomendaciones.

## Estado actual

Implementado y verificado hasta el momento:

- API Go mínima (`net/http`) con el endpoint `GET /health`, conectada
  realmente a PostgreSQL (pgx/v5) y Redis (go-redis/v9).
- Infraestructura local con Docker Compose: PostgreSQL, Redis y la API,
  con healthchecks y volumen persistente para PostgreSQL.

El resto del flujo (auth, likes, recomendaciones, worker, TMDB, Groq,
frontend Flutter) todavía no está implementado.

## Requisitos

- Docker y Docker Compose.

## Configuración

Copiar `.env.example` a `.env` y completar los valores necesarios
(por ejemplo, `POSTGRES_PASSWORD`, que se deja vacío en el ejemplo a propósito):

```bash
cp .env.example .env
```

## Levantar los servicios

```bash
docker compose up --build
```

Esto levanta tres servicios:

- `postgres` (PostgreSQL 16)
- `redis` (Redis 7)
- `api` (API Go, expuesta en el puerto definido por `API_PORT`, por defecto `8080`)

## Verificar que la API responde

```bash
curl http://localhost:8080/health
```

Si PostgreSQL y Redis responden, devuelve `200 OK`:

```json
{"status":"ok","postgres":"ok","redis":"ok"}
```

Si alguna dependencia no responde, devuelve `503 Service Unavailable` con el
detalle de cuál falló, por ejemplo:

```json
{"status":"degraded","postgres":"ok","redis":"error: ..."}
```

## Detener los servicios

```bash
docker compose down
```

Esto detiene y elimina los contenedores conservando el volumen de datos de
PostgreSQL. Para borrar también los datos persistidos: `docker compose down -v`.

Las decisiones de arquitectura y las reglas de trabajo están en [CLAUDE.md](CLAUDE.md).
