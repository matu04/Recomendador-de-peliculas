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
  (contraseña hasheada con Argon2id), emisión de JWT y middleware que
  protege rutas mediante el token.
- Catálogo de películas: `GET /api/v1/movies/popular` y
  `GET /api/v1/movies/search?q=...`, protegidos con JWT, que consultan
  TMDB desde el backend (nunca desde el frontend) usando el API Read
  Access Token como Bearer token. No se persiste el catálogo de TMDB.
- Likes: `PUT/DELETE /api/v1/likes/{tmdb_movie_id}` y `GET /api/v1/likes`,
  protegidos con JWT. El usuario nunca envía su propio `user_id`: sale
  siempre del token. Se persiste únicamente un snapshot mínimo de la
  película (`title`, `poster_path`), sin acoplar `likes` al módulo
  `movies` ni volver a consultar TMDB al dar like.

El resto del flujo (recomendaciones, worker, Groq, frontend Flutter)
todavía no está implementado.

## Requisitos

- Docker y Docker Compose.

## Configuración

Copiar `.env.example` a `.env` y completar los valores necesarios
(por ejemplo, `POSTGRES_PASSWORD`, `JWT_SECRET` y `TMDB_ACCESS_TOKEN`,
que se dejan vacíos en el ejemplo a propósito). `TMDB_ACCESS_TOKEN` es el
API Read Access Token de TMDB (no la API key v3); se usa como Bearer
token desde el backend y nunca se expone al frontend:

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

## Catálogo de películas (TMDB)

Requieren el header `Authorization: Bearer <jwt>` obtenido en el login.

```bash
curl http://localhost:8080/api/v1/movies/popular \
  -H "Authorization: Bearer <jwt>"

curl "http://localhost:8080/api/v1/movies/search?q=matrix" \
  -H "Authorization: Bearer <jwt>"
```

Ambos aceptan `?page=` (por defecto `1`, rango válido `1`-`500`).
Devuelven `200 OK` con `{"page":...,"total_pages":...,"total_results":...,"results":[{"id":...,"title":"...","poster_path":"...","overview":"...","release_date":"..."}]}`.

Respuestas de error:

- `401 Unauthorized` si falta el JWT o es inválido.
- `400 Bad Request` si `page` no es numérico o está fuera de `1`-`500`,
  o si `search` no recibe `q`.
- `502 Bad Gateway` si TMDB no responde correctamente (timeout, error de
  red o respuesta no exitosa); el detalle no se expone al cliente.

## Likes

Requieren el header `Authorization: Bearer <jwt>`. El `user_id` siempre
sale del token; el cliente nunca lo envía.

```bash
curl -X PUT http://localhost:8080/api/v1/likes/603 \
  -H "Authorization: Bearer <jwt>" \
  -H "Content-Type: application/json" \
  -d '{"title":"The Matrix","poster_path":"/aOIuZAjPaRIE6CMzbazvcHuHXDc.jpg"}'

curl -X DELETE http://localhost:8080/api/v1/likes/603 \
  -H "Authorization: Bearer <jwt>"

curl http://localhost:8080/api/v1/likes \
  -H "Authorization: Bearer <jwt>"
```

`PUT` recibe `title` (obligatorio) y `poster_path` (opcional, puede ser
`null`) como snapshot mínimo de la película — no se consulta TMDB al dar
like. Es un upsert idempotente: devuelve `200 OK` tanto si crea el like
como si actualiza uno existente para la misma película, con el estado
persistido en el body.

`DELETE` es idempotente: devuelve `204 No Content` exista o no el like.

`GET` devuelve `200 OK` con `{"likes":[...]}` (`{"likes":[]}` si no tiene
likes), ordenados por fecha de creación descendente.

Respuestas de error:

- `401 Unauthorized` si falta el JWT o es inválido.
- `400 Bad Request` si `tmdb_movie_id` no es un entero positivo, o si
  (en `PUT`) `title` falta o queda vacío tras quitar espacios.

## Detener los servicios

```bash
docker compose down
```

Esto detiene y elimina los contenedores conservando el volumen de datos de
PostgreSQL. Para borrar también los datos persistidos: `docker compose down -v`.

Las decisiones de arquitectura y las reglas de trabajo están en [CLAUDE.md](CLAUDE.md).
