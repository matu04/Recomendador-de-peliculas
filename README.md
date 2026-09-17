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
- Esquema inicial de PostgreSQL (`users`, `movie_likes`,
  `recommendation_requests`, `recommendations`, `recommendation_feedback`)
  gestionado con migraciones versionadas (`golang-migrate`), aplicadas
  automáticamente al levantar el entorno.
- Autenticación inicial: registro y login con username/password
  (contraseña hasheada con Argon2id), emisión de JWT y middleware para
  validar el token en rutas protegidas futuras.

El resto del flujo (likes, recomendaciones, worker, TMDB, Groq,
frontend Flutter) todavía no está implementado.

## Requisitos

- Docker y Docker Compose.

## Configuración

Copiar `.env.example` a `.env` y completar los valores necesarios
(por ejemplo, `POSTGRES_PASSWORD` y `JWT_SECRET`, que se dejan vacíos en el
ejemplo a propósito):

```bash
cp .env.example .env
```

## Levantar los servicios

```bash
docker compose up --build
```

Esto levanta cuatro servicios:

- `postgres` (PostgreSQL 16)
- `redis` (Redis 7)
- `migrate` (aplica las migraciones de `backend/migrations` contra
  PostgreSQL y termina; la API espera a que finalice con éxito antes de
  arrancar)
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

## Registro y login

```bash
curl -X POST http://localhost:8080/api/v1/auth/register \
  -H "Content-Type: application/json" \
  -d '{"username":"mateo","password":"clave-segura-123"}'
```

Devuelve `201 Created` con `{"id":"<uuid>","username":"mateo"}`, o
`409 Conflict` si el username ya existe.

```bash
curl -X POST http://localhost:8080/api/v1/auth/login \
  -H "Content-Type: application/json" \
  -d '{"username":"mateo","password":"clave-segura-123"}'
```

Devuelve `200 OK` con `{"token":"<jwt>","expires_at":"..."}`, o
`401 Unauthorized` si las credenciales son incorrectas.

## Detener los servicios

```bash
docker compose down
```

Esto detiene y elimina los contenedores conservando el volumen de datos de
PostgreSQL. Para borrar también los datos persistidos: `docker compose down -v`.

Las decisiones de arquitectura y las reglas de trabajo están en [CLAUDE.md](CLAUDE.md).
