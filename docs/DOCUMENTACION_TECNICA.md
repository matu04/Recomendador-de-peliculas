# Movienight — Documentación técnica

Prueba técnica de Junior Software Developer para Instant.
Repositorio: <https://github.com/matu04/Recomendador-de-peliculas>

## Índice

1. [Introducción](#1-introducción)
2. [Arquitectura](#2-arquitectura)
3. [Tecnologías y justificación](#3-tecnologías-y-justificación)
4. [Endpoints de la API](#4-endpoints-de-la-api)
5. [Flujo de recomendaciones y rate limiting](#5-flujo-de-recomendaciones-y-rate-limiting)
6. [Ejecución local](#6-ejecución-local)
7. [Limitaciones](#7-limitaciones)

Herramientas de desarrollo: [DEVELOPMENT_TOOLS.md](DEVELOPMENT_TOOLS.md).
Instrucciones Markdown del proceso: [entrega-md/](entrega-md/README.md).

---

## 1. Introducción

**Movienight** recomienda películas a cada usuario según sus gustos. El usuario
se registra, completa un onboarding (géneros preferidos o a evitar y al menos
**5 películas favoritas**) y pide una recomendación; un modelo de lenguaje
propone una película y explica por qué.

Funcionalidades principales:

- Registro e inicio de sesión (usuario y contraseña).
- Catálogo de TMDB: populares, búsqueda y ficha con tráiler.
- Colecciones propias: favoritas, vistas (puntuación de 1 a 5) y "Me interesa".
- Recomendaciones con criterios opcionales (ánimo, duración, nota, idioma),
  historial, feedback "me interesa / no me interesa" y traducción es/en de la
  explicación.
- Perfil con nombre visible y foto.

La API responde `202 Accepted` al recibir la solicitud; un **worker** la
procesa en segundo plano (Groq + TMDB) y guarda el resultado en PostgreSQL. La
interfaz consulta el estado cada 2 segundos hasta que está lista.

## 2. Arquitectura

![Arquitectura de Movienight](architecture/architecture-diagram.svg)

**Servicios de Docker Compose:**

| Servicio | Rol |
|---|---|
| `frontend` | Contenedor Nginx: sirve los archivos estáticos de Flutter Web, reenvía `/api/` a la API y cachea los pósters de TMDB (`/img/...`). |
| `api` | API HTTP en Go (`cmd/api`, puerto interno 8080). |
| `worker` | Proceso Go (`cmd/worker`), misma base de código que la API. Consume la cola, llama a Groq y TMDB y persiste el resultado. Una sola instancia. |
| `postgres` | PostgreSQL 16, fuente de verdad. |
| `redis` | Redis 7: cola de trabajo y caché de la lista de géneros. |
| `migrate` | Aplica las migraciones y termina (no figura en el diagrama por no ser un servicio permanente). |

**Externos:** **Groq** (inferencia, solo el worker) y **TMDB** (catálogo: la API
para navegar, el worker para identificar la película sugerida; los pósters los
pide Nginx a `image.tmdb.org`). El volumen **`avatars_data`** guarda las fotos
de perfil en disco (nunca en PostgreSQL).

**Conexiones:**

- Flutter Web se ejecuta **en el navegador**; Nginx solo sirve sus archivos
  estáticos. El navegador habla solo con Nginx, en el mismo origen (sin CORS).
- Nginx → API (`/api/`) y Nginx → CDN de imágenes de TMDB (`/img/`, con caché).
- API → PostgreSQL, Redis (encola), TMDB (catálogo) y volumen de fotos.
- Worker ← Redis (consume); Worker → Groq (tras el rate limiter), TMDB (resuelve
  la película) y PostgreSQL (persiste).
- Flutter nunca accede a TMDB ni a Groq y no contiene claves.

PostgreSQL guarda usuarios, preferencias, favoritas, vistas, "Me interesa",
solicitudes de recomendación (con su estado), recomendaciones, feedback y
traducciones. Redis solo coordina trabajo pendiente: no es fuente de verdad.

## 3. Tecnologías y justificación

| Tecnología | Uso en Movienight | Por qué |
|---|---|---|
| **Flutter** (Riverpod, go_router) | Toda la interfaz. Riverpod gestiona el estado; go_router, la navegación. | Un único código base pensado para portabilidad: `lib/` no depende de Web, así que llegar a iOS/Android es un ajuste menor, no una reescritura (ver sección 7). Docker Compose compila y sirve solo la versión Web. |
| **Go** (`net/http`) | API y worker como dos ejecutables del mismo módulo, organizados por funcionalidad. | Binarios livianos, goroutines para el worker y biblioteca estándar suficiente: sin framework web. |
| **PostgreSQL 16** (pgx) | Fuente de verdad. Restricciones: `username` único, un like por usuario/película, una recomendación por solicitud, enum de estados. | Integridad transaccional: la recomendación y `COMPLETED` se guardan en una sola transacción. |
| **Redis 7** | Cola con dos listas (`recommendations:pending` / `:processing`) mediante `BLMOVE`; caché de géneros compartida entre API y worker. | Cola simple con reserva atómica del mensaje, sin un broker adicional. |
| **Docker Compose** | Levanta todo el sistema con healthchecks y migraciones automáticas. | Entorno reproducible desde cero con un comando. |
| **Nginx** | Sirve Flutter, hace de proxy de la API y cachea pósters. | Mismo origen (sin CORS) y sin exponer credenciales al navegador. |
| **Groq** (`openai/gpt-oss-20b` por defecto) | Genera la sugerencia (título, año, motivo) y traduce explicaciones, con `json_schema` estricto. | Inferencia de baja latencia. Groq no decide el `tmdb_movie_id`: la película se identifica luego en TMDB. |
| **TMDB** | Catálogo, búsqueda, géneros, tráiler y verificación de la sugerencia. | Fuente pública de datos cinematográficos. No se replica el catálogo: solo un snapshot mínimo (`tmdb_movie_id`, `title`, `poster_path`). |
| **Argon2id** | Hash de contraseñas (t=3, 64 MiB, 4 hilos). | Algoritmo recomendado para contraseñas. |
| **JWT (HS256)** | Autenticación; el `user_id` sale siempre del token. Expira a los 60 min por defecto. | Sesión sin estado, suficiente para este alcance. |
| **golang-migrate** | Migraciones versionadas en `backend/migrations`. | Esquema reproducible. |

Librerías principales: `pgx`, `go-redis`, `golang-jwt` y `x/crypto` (Go);
`http`, `shared_preferences` e `intl` (Flutter).

## 4. Endpoints de la API

Hay **30 endpoints**, registrados en `backend/cmd/api/main.go`.

**Convenciones**

- Las rutas de negocio llevan el prefijo `/api/v1`. El navegador accede vía
  Nginx (`http://localhost:3000/api/v1/...`), que reenvía la ruta sin cambios a
  `api:8080`. La API también se publica en `127.0.0.1:8080`.
- **Auth = Sí** exige `Authorization: Bearer <token>`; sin token válido:
  `401 {"error":"token inválido"}`.
- JSON en cuerpos y respuestas (salvo la foto de perfil). Errores:
  `{"error":"mensaje"}`. `500 {"error":"error interno"}` es posible en toda
  ruta y no se repite abajo.
- `{id}` y `{tmdb_movie_id}` son enteros positivos de TMDB (inválido → `400`).
  `language` acepta `es` o `en` (por defecto `es`).

### 4.1 Salud (ruta interna)

| Método | Ruta | Auth | Respuestas |
|---|---|---|---|
| GET | `/health` | No | `200 {"status":"ok","postgres":"ok","redis":"ok"}`; `503` con `"status":"degraded"` si falla una dependencia. Se usa en el healthcheck de Docker; no lleva `/api` y solo se alcanza en `localhost:8080`. |

### 4.2 Autenticación

| Método | Ruta | Auth | Cuerpo | Respuestas |
|---|---|---|---|---|
| POST | `/api/v1/auth/register` | No | `username` (3–32), `password` (8–128) | `201 {"id","username"}`; `400`; `409` username ya registrado |
| POST | `/api/v1/auth/login` | No | `username`, `password` | `200 {"token","expires_at"}`; `400`; `401` credenciales inválidas |

### 4.3 Catálogo (TMDB)

| Método | Ruta | Auth | Parámetros | Respuestas |
|---|---|---|---|---|
| GET | `/api/v1/movies/popular` | Sí | `page` (1–500), `language` | `200 {"page","total_pages","total_results","results":[{"id","title","poster_path","overview","release_date"}]}`; `400`; `502` |
| GET | `/api/v1/movies/search` | Sí | `q` (obligatorio), `page`, `language` | igual que `popular` |
| GET | `/api/v1/movies/genres` | Sí | `language` | `200 {"genres":[{"id","name"}]}`; `400`; `502` |
| GET | `/api/v1/movies/{id}` | Sí | `language` | `200 {"id","title","overview","poster_path","release_date","runtime","genres":[…],"trailer":{"site","key","name"}\|null}`; `400`; `404`; `502` |
| GET | `/api/v1/movies/{id}/poster` | Sí | — | `200 {"poster_path"}` (vacío si no hay); `400`; `404`; `502` |

(`502` = TMDB no disponible.)

### 4.4 Perfil y preferencias

| Método | Ruta | Auth | Cuerpo | Respuestas |
|---|---|---|---|---|
| GET | `/api/v1/me` | Sí | — | `200 {"id","username","display_name","has_avatar","favorites_count","min_favorites","has_preferences","can_request_recommendation","onboarding_completed"}` |
| PUT | `/api/v1/me/profile` | Sí | `{"display_name": texto \| null}` (máx. 40; `null` o vacío restaura el username) | `200 {"username","display_name","has_avatar"}`; `400` |
| GET | `/api/v1/me/avatar` | Sí | — | `200` imagen (con `ETag`; `304` si coincide `If-None-Match`); `404` sin foto |
| PUT | `/api/v1/me/avatar` | Sí | bytes de la imagen (no multipart); JPEG o PNG, máx. 2 MiB | `200 {"username","display_name","has_avatar"}`; `413`; `415` |
| DELETE | `/api/v1/me/avatar` | Sí | — | `204` |
| GET | `/api/v1/me/preferences` | Sí | — | `200 {"favorite_genre_ids":[],"avoided_genre_ids":[],"taste_description":"","configured":bool}` |
| PUT | `/api/v1/me/preferences` | Sí | `favorite_genre_ids`, `avoided_genre_ids` (máx. 20 c/u), `taste_description` (máx. 500) | `200` (mismo formato, `configured: true`); `400` |

### 4.5 Favoritas, vistas y "Me interesa"

Las tres colecciones guardan un snapshot mínimo de la película. Los `PUT` son
idempotentes y los `DELETE` devuelven `204`.

| Método | Ruta | Auth | Cuerpo | Respuestas |
|---|---|---|---|---|
| GET | `/api/v1/likes` | Sí | — | `200 {"likes":[{"tmdb_movie_id","title","poster_path","created_at"}]}` |
| PUT | `/api/v1/likes/{tmdb_movie_id}` | Sí | `title` (obligatorio), `poster_path` (opcional) | `200` con la favorita; `400` |
| DELETE | `/api/v1/likes/{tmdb_movie_id}` | Sí | — | `204` |
| GET | `/api/v1/watched` | Sí | — | `200 {"watched":[{"tmdb_movie_id","title","poster_path","rating","created_at","updated_at"}]}` |
| PUT | `/api/v1/watched/{tmdb_movie_id}` | Sí | `title` (obligatorio), `poster_path`, `rating` (opcional, 1–5; sin `rating` conserva el previo) | `200` con la vista; `400` |
| DELETE | `/api/v1/watched/{tmdb_movie_id}` | Sí | — | `204` |
| DELETE | `/api/v1/watched/{tmdb_movie_id}/rating` | Sí | — | `204` (quita solo la puntuación) |
| GET | `/api/v1/interests` | Sí | — | `200 {"interests":[{"tmdb_movie_id","title","poster_path","created_at"}]}` |
| PUT | `/api/v1/interests/{tmdb_movie_id}` | Sí | `title` (obligatorio), `poster_path` (opcional) | `200` con el ítem; `400` |
| DELETE | `/api/v1/interests/{tmdb_movie_id}` | Sí | — | `204` |

### 4.6 Recomendaciones

| Método | Ruta | Auth | Parámetros / cuerpo | Respuestas |
|---|---|---|---|---|
| POST | `/api/v1/recommendations` | Sí | cuerpo opcional (ver abajo) | `202 {"request_id","status":"PENDING"}`; `400`; `422` faltan favoritas (`{"error","code":"not_enough_favorites","required":5,"current":N}`); `503` no se pudo encolar (`request_id` incluido; queda `FAILED`) |
| GET | `/api/v1/recommendations` | Sí | `language` | `200 {"requests":[…]}` (hasta 50, la más reciente primero) |
| GET | `/api/v1/recommendations/{request_id}` | Sí | `language` | `200` (ver abajo); `400`; `404` (no existe o es de otro usuario) |
| PUT | `/api/v1/recommendations/{request_id}/feedback` | Sí | `{"interested": true\|false}` (obligatorio) | `200 {"request_id","feedback"}`; `400`; `404`; `409` si aún no está `COMPLETED` |
| DELETE | `/api/v1/recommendations/{request_id}/feedback` | Sí | — | `204`; `404`; `409` |

**Cuerpo de POST** (todo opcional; campos desconocidos se rechazan):

| Campo | Valores |
|---|---|
| `mood` | `happy`, `sad`, `romantic`, `nostalgic`, `relaxed`, `adventurous`, `reflective`, `laugh`, `thrill`, `scare` |
| `duration` | `short`, `medium`, `long` |
| `note` | texto libre, hasta 300 caracteres |
| `locale` | `es` (por defecto) o `en`: idioma de la explicación |

**Respuesta de GET `/recommendations/{request_id}`:**

```json
{
  "request_id": "<uuid>",
  "status": "PENDING | PROCESSING | RETRYING | COMPLETED | FAILED",
  "attempts": 1,
  "last_error": null,
  "created_at": "2026-01-01T12:00:00Z",
  "updated_at": "2026-01-01T12:00:05Z",
  "recommendation": {
    "tmdb_movie_id": 603,
    "title": "...",
    "poster_path": "/....jpg",
    "reasoning": "...",
    "reasoning_language": "es",
    "translation_status": "READY"
  },
  "feedback": null,
  "params": { "mood": "", "duration": "", "note": "", "locale": "es" }
}
```

`recommendation` es `null` salvo en `COMPLETED`. Si `language` difiere del
idioma original, `translation_status` puede ser `PENDING` (con `reasoning`
vacío mientras se traduce) o `FAILED`. Cada ítem del historial tiene este mismo
formato.

## 5. Flujo de recomendaciones y rate limiting

1. **Recepción.** `POST /api/v1/recommendations` valida los parámetros y exige
   al menos 5 favoritas (`422` si no).
2. **Persistencia y encolado.** La API inserta la solicitud en PostgreSQL
   (`PENDING`), agrega su `request_id` a `recommendations:pending` en Redis y
   responde `202`. Si el encolado falla, queda `FAILED` y responde `503`.
3. **Consumo.** El worker reserva el mensaje con `BLMOVE` (`pending` →
   `processing`), pasa la solicitud a `PROCESSING` (suma `attempts`) y lee
   favoritas, vistas, "Me interesa", feedback y preferencias del usuario.
4. **Groq.** Espera turno del rate limiter y pide una sugerencia (título, año y
   motivo) con salida `json_schema` estricta.
5. **TMDB.** Identifica la película por título y año. Si es ambigua, ya es
   favorita, vista o "no me interesa", o es de un género a evitar, descarta la
   sugerencia y reintenta pidiendo otra.
6. **Resultado.** En una sola transacción guarda la recomendación (snapshot y
   explicación) y marca `COMPLETED`; recién entonces confirma (`Ack`) el mensaje
   en Redis.
7. **Consulta.** Flutter hace polling de `GET /recommendations/{request_id}`
   cada 2 segundos hasta `COMPLETED` o `FAILED`.

**Estados:** `PENDING → PROCESSING → COMPLETED`; ante un fallo temporal
`PROCESSING → RETRYING → PROCESSING`; `FAILED` es terminal. Los reintentos son
limitados (`RECOMMENDATION_MAX_ATTEMPTS`, 4 por defecto) con backoff
exponencial (2 s, 4 s, 8 s…, tope 60 s); ante un `429` de Groq se respeta
`Retry-After` (la espera es el mayor entre ambos). Un error definitivo (4xx)
pasa a `FAILED`. Al reiniciar, el worker devuelve a `pending` lo que quedó en
`processing`. `last_error` solo guarda mensajes genéricos; el detalle va a los
logs.

**Traducciones.** Con `?language=` distinto del original, la API encola la
traducción en otra lista de Redis, que el mismo worker atiende en una goroutine.

**Rate limiting hacia Groq**

- **Algoritmo:** Token Bucket
  ([ratelimiter.go](../backend/internal/recommendations/ratelimiter.go)).
- **Configuración:** `GROQ_RATE_PER_MINUTE` (10 por defecto) con ráfaga de 1: una
  llamada a la vez y, con el valor por defecto, una cada 6 s.
- **Dónde se aplica:** en el worker, antes de cada llamada a Groq (no a TMDB). Lo
  comparten las recomendaciones y las traducciones.
- **Alcance:** limitador **en memoria de un único proceso**; no está coordinado
  entre workers ni refleja el límite real de la cuenta de Groq.

## 6. Ejecución local

**Requisitos:** Docker con Docker Compose (Linux o macOS). No hace falta
instalar Go ni Flutter: el build del frontend descarga Flutter 3.47.5.

1. Crear el archivo de entorno (`.env` no se versiona):

   ```bash
   cp .env.example .env
   ```

2. Completar en `.env` los valores que la plantilla deja vacíos:

   | Variable | Contenido |
   |---|---|
   | `POSTGRES_PASSWORD` | Contraseña de PostgreSQL (a elección). |
   | `JWT_SECRET` | Cadena larga y aleatoria para firmar los JWT. |
   | `TMDB_ACCESS_TOKEN` | *API Read Access Token* de TMDB (no la API key v3). |
   | `GROQ_API_KEY` | API key de Groq. |

   El resto tiene valores por defecto (`FRONTEND_PORT=3000`, `API_PORT=8080`,
   `GROQ_MODEL`, `GROQ_RATE_PER_MINUTE=10`, `RECOMMENDATION_MAX_ATTEMPTS=4`,
   `JWT_EXPIRATION_MINUTES=60`).

3. Levantar el sistema y abrir <http://localhost:3000>:

   ```bash
   docker compose up --build
   ```

> `docker compose up --build` requiere el paso 2: sin `POSTGRES_PASSWORD`
> PostgreSQL no arranca, y sin `JWT_SECRET`, `TMDB_ACCESS_TOKEN` o
> `GROQ_API_KEY` la API o el worker fallan al iniciar. La primera compilación
> del frontend tarda varios minutos.

**Puertos:** el frontend escucha en `3000` en todas las interfaces; API (`8080`),
PostgreSQL (`5432`) y Redis (`6379`, sin contraseña) solo en `127.0.0.1`.
Comprobación: `curl http://localhost:8080/health`.

**Sin claves reales:** existe un modo con proveedores falsos de Groq y TMDB,
que no consume cuota y genera recomendaciones ficticias (no es un uso real):

```bash
docker compose -f docker-compose.yml -f docker-compose.fake.yml up --build
```

**Tests:** `cd backend && go test ./...` y `cd frontend && flutter test`.

## 7. Limitaciones

- **Un solo worker.** La recuperación al arrancar y el reencolado asumen una
  única instancia secuencial; un `Retry-After` largo bloquea la cola.
- **Cola sin garantías fuertes.** Redis no es fuente de verdad ni ofrece
  *exactly-once*; hay ventanas de fallo conocidas (por ejemplo, un `Ack` que
  falla).
- **Sesión.** En Web el JWT se guarda en `localStorage`; no hay refresh tokens,
  roles, OAuth ni cambio de contraseña.
- **Fotos de perfil.** Solo JPEG/PNG de hasta 2 MiB, guardadas sin reprocesar:
  pueden conservar metadatos EXIF.
- **Entorno local.** Sin HTTPS ni preparación para exposición pública.
- **Portabilidad a iOS/Android, a un ajuste de distancia.** El código de
  `lib/` es el mismo para las tres plataformas —no depende de nada propio de
  Web— y las carpetas `ios/`/`android/` ya están generadas: la elección de
  Flutter se pensó con esto en mente. Docker Compose hoy solo compila y sirve
  la versión Web; para generar un `.apk`/`.ipa` faltan dos ajustes menores, no
  cambios de arquitectura: pasar `apiBaseUrl` (`lib/core/providers.dart`) de
  la ruta relativa `/api/v1` a una URL absoluta (`--dart-define=API_BASE_URL=...`)
  con la API publicada en una dirección alcanzable desde el dispositivo (hoy
  solo en `127.0.0.1`), y declarar en iOS los permisos de fotos/cámara para la
  foto de perfil. Esa compilación no se hizo ni se verificó en este entorno.
- **Calidad de la recomendación.** Depende del modelo de Groq; el sistema valida
  la película contra TMDB pero no garantiza que sea la mejor opción.
