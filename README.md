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
- Núcleo asíncrono de recomendaciones (sin Groq todavía): un worker Go
  separado (`cmd/worker`, mismo binario base que la API vía Docker
  multi-stage) consume solicitudes desde Redis y las lleva de `PENDING`
  a `PROCESSING` en PostgreSQL. `POST /api/v1/recommendations` y
  `GET /api/v1/recommendations/{request_id}` ya están protegidos con
  JWT y aislados por usuario. Ver la sección **Recomendaciones** más
  abajo para el detalle del diseño de la cola.

El resto del flujo (Groq, generación real de la recomendación, listado
de recomendaciones completadas, frontend Flutter) todavía no está
implementado.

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

Esto levanta cinco servicios:

- `postgres` (PostgreSQL 16)
- `redis` (Redis 7)
- `migrate` (aplica las migraciones de `backend/migrations` contra
  PostgreSQL y termina; la API espera a que finalice con éxito antes de
  arrancar)
- `api` (API Go, expuesta en el puerto definido por `API_PORT`, por defecto `8080`)
- `worker` (worker Go que consume `recommendations:pending` en Redis;
  mismo `Dockerfile` que `api`, mediante build multi-stage con un target
  distinto para cada binario)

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

## Recomendaciones (checkpoint sin Groq)

Este checkpoint prueba la tubería completa `API → PostgreSQL → Redis →
worker → PostgreSQL` sin todavía generar una recomendación real: el
worker lleva la solicitud de `PENDING` a `PROCESSING` y ahí se detiene.
La generación real vía Groq, con las transiciones restantes del estado
(`PROCESSING → COMPLETED/FAILED/RETRYING`), se implementa en el próximo
bloque.

```bash
curl -X POST http://localhost:8080/api/v1/recommendations \
  -H "Authorization: Bearer <jwt>"

curl http://localhost:8080/api/v1/recommendations/<request_id> \
  -H "Authorization: Bearer <jwt>"
```

`POST` no recibe body. Responde `202 Accepted` con
`{"request_id":"...","status":"PENDING"}`. Si el encolado en Redis falla,
la solicitud queda persistida como `FAILED` (con el motivo en
`last_error`) y la API responde `503 Service Unavailable` incluyendo el
mismo `request_id`, para que se pueda consultar su estado igual.

`GET` responde `200 OK` con:

```json
{
  "request_id": "...",
  "status": "PENDING|PROCESSING|RETRYING|COMPLETED|FAILED",
  "attempts": 0,
  "last_error": null,
  "created_at": "...",
  "updated_at": "..."
}
```

`404 Not Found` si la solicitud no existe **o** pertenece a otro
usuario (mismo criterio que en likes: no se distingue, para no filtrar
existencia de recursos ajenos). `400 Bad Request` si `request_id` no es
un UUID válido.

### Diseño de la cola en Redis

Dos listas, no una: `recommendations:pending` y
`recommendations:processing`.

- El worker reclama trabajo con `BLMOVE pending processing LEFT RIGHT
  <timeout>` (comando vigente de Redis; reemplaza al `BRPOPLPUSH`
  deprecado desde 6.2). El mensaje sale de `pending` y entra a
  `processing` de forma atómica — nunca desaparece "en el aire".
- Tras un resultado definitivo (la transición en PostgreSQL tuvo éxito,
  o la solicitud ya estaba en un estado terminal), el worker hace `Ack` (`LREM`)
  y lo saca de `processing`.
- Si `PostgreSQL` falla con un error real de infraestructura durante la
  transición, el worker **no** ackea: devuelve el mensaje de
  `processing` a `pending` con `Requeue` (`LMOVE`) y espera un breve
  backoff antes de continuar, para no generar un hot loop si la base
  sigue caída. Este caso no incrementa `attempts`, porque no hubo un
  intento real de procesamiento.
- Al arrancar, el worker recupera con `ReclaimAbandoned` todo lo que
  haya quedado en `processing` (restos de una corrida anterior que
  murió a mitad de camino) y lo devuelve a `pending`.

Esta recuperación al arranque se apoya explícitamente en que corre un
único worker: si hay algo en `processing` al iniciar, solo puede ser un
resto de este mismo proceso en una corrida anterior. **Deja de ser
válida si en el futuro se ejecuta más de un worker**, y debería
reemplazarse por un mecanismo que distinga trabajo "en curso" de
"abandonado" (por ejemplo, Redis Streams con `XPENDING`/`XCLAIM`).

### Máquina de estados en PostgreSQL

Todas las transiciones son `UPDATE` con guard sobre el estado de origen,
así un intento tardío o un mensaje duplicado no puede pisar un estado ya
resuelto:

| Transición | Origen permitido |
|---|---|
| `→ PROCESSING` (`ClaimForProcessing`, suma `attempts`) | `PENDING`, `RETRYING`, `PROCESSING` |
| `→ RETRYING` (`MarkRetrying`) | `PROCESSING` |
| `→ FAILED` (`MarkProcessingFailed`) | `PROCESSING` |
| `→ FAILED` (`MarkFailed`, falló el enqueue inicial) | `PENDING` |
| `→ COMPLETED` (`Complete`) | `PROCESSING` |

`Complete` guarda la recomendación y marca la request `COMPLETED` en una
sola transacción, y `recommendations.request_id` es `UNIQUE`: una request
tiene como máximo una recomendación. `COMPLETED` y `FAILED` son terminales.

Reclamar desde `PROCESSING` es lo que permite recuperar una request cuyo
worker murió a mitad de un intento (el mensaje vuelve a `pending` por
`ReclaimAbandoned` y el nuevo claim la retoma; cuenta como un intento
más). Como consecuencia, `ClaimForProcessing` **ya no impide por sí solo**
que dos claims concurrentes sobre una request `PROCESSING` ganen ambos: la
exclusión mutua descansa en el invariante de un único worker secuencial.

### Garantías de entrega (y sus límites)

Desde que un mensaje entra correctamente a Redis, pasar por `pending` →
`processing` (en vez de desaparecer al ser tomado, como con un `BLPOP`
simple) y recuperar lo que quedó en `processing` al reiniciar permite,
**bajo los invariantes actuales** (un único worker secuencial, Redis sin
pérdida de datos), recuperar trabajo abandonado. No es una garantía
absoluta:

- **No ofrecemos *exactly-once***: un mismo `request_id` puede procesarse
  más de una vez a nivel de cola (crash + reclamo al arranque, u otro bug
  productor). Los duplicados sobre una request ya `COMPLETED`/`FAILED` son
  inocuos porque esos estados no se reclaman.
- **No ofrecemos durabilidad absoluta de la cola**: Redis no es fuente de
  verdad y su persistencia depende de su configuración.
- **No afirmamos una garantía *at-least-once* incondicional de punta a
  punta.** Hay ventanas de fallo conocidas y deliberadamente aceptadas:
  - si el `Ack` posterior al resultado falla (por ejemplo, un error
    transitorio de Redis), el mensaje puede quedar en `processing` sin
    reintentarse hasta el próximo reinicio del worker;
  - si el `Enqueue` inicial falla **y** el intento posterior de marcar
    la solicitud como `FAILED` también falla, puede quedar una
    solicitud `PENDING` en PostgreSQL que nunca llegó a entrar a Redis
    — invisible para `ReclaimAbandoned` o cualquier reinicio del
    worker, porque nunca estuvo en la cola.

Cerrar estas ventanas por completo requeriría mecanismos adicionales
(reconciliación periódica entre PostgreSQL y Redis, un patrón outbox, o
un *visibility timeout* con reclamo automático) que quedan fuera de este
alcance.

## Detener los servicios

```bash
docker compose down
```

Esto detiene y elimina los contenedores conservando el volumen de datos de
PostgreSQL. Para borrar también los datos persistidos: `docker compose down -v`.

Las decisiones de arquitectura y las reglas de trabajo están en [CLAUDE.md](CLAUDE.md).
