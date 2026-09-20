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
  con healthchecks y volúmenes persistentes para PostgreSQL y las fotos de perfil.
- Esquema inicial de PostgreSQL (`users`, `movie_likes`,
  `recommendation_requests`, `recommendations`, `recommendation_feedback`,
  `movie_watches` y `movie_interests`)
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
- Recomendaciones asíncronas: un worker Go separado (`cmd/worker`, mismo
  binario base que la API vía Docker multi-stage) consume solicitudes
  desde Redis, pide una película a Groq según los likes del usuario, la
  identifica en TMDB y guarda la recomendación en PostgreSQL, con
  reintentos, rate limiting y recuperación ante caídas.
  `POST /api/v1/recommendations` y
  `GET /api/v1/recommendations/{request_id}` están protegidos con JWT y
  aislados por usuario. Ver la sección **Recomendaciones** más abajo.

- Perfil propio y onboarding: `GET /api/v1/me` y
  `GET/PUT /api/v1/me/preferences` (géneros preferidos, géneros a evitar y
  descripción opcional de gustos), más `GET /api/v1/movies/genres`. Se exige
  un mínimo de 5 películas favoritas para solicitar una recomendación. Ver
  **Perfil y preferencias** más abajo.
- Recomendaciones personalizadas: `POST /api/v1/recommendations` admite
  parámetros opcionales (ánimo, duración, nota e idioma) que se persisten y,
  junto con las preferencias y las favoritas, llegan al prompt de Groq. Ver
  **Recomendaciones** más abajo. `GET /api/v1/movies/{id}` devuelve la ficha
  de una película con su tráiler.
- Frontend Flutter Web (`frontend/`) con estética cinematográfica oscura:
  registro, login, onboarding, Inicio (formulario de recomendación con
  estados, resultado con explicación, "Repetir criterios" y "Nueva
  recomendación", y destacadas de TMDB), fichas de
  película con tráiler y Mi perfil (preferencias, favoritas, historial y
  ajustes). Español (idioma por defecto) e inglés, responsive; la elección se
  guarda en el navegador o dispositivo y no se pisa al iniciar sesión. Los pósters
  siempre son los originales en inglés. Ver **Frontend** más abajo.
- Modo de pruebas con proveedores falsos de Groq y TMDB
  (`docker-compose.fake.yml`): recorre el flujo completo sin claves y sin
  consumir cuota. Ver **Tests**.

- Películas vistas, puntuaciones de 1 a 5 y feedback "me interesa / no me
  interesa" sobre las recomendaciones. Excluyen películas de futuras
  recomendaciones y alimentan el prompt. Ver **Películas vistas y
  puntuaciones** y **Feedback sobre una recomendación** más abajo.

- "Me interesa": colección propia de películas que el usuario quiere ver,
  distinta de favoritas y vistas, que se marca desde la ficha o desde el feedback
  de una recomendación. Ver **Me interesa** más abajo.

- Identidad visible: nombre visible editable (independiente del username de
  login) y foto de perfil opcional, guardada en un volumen local. Ver **Nombre
  visible y foto de perfil** más abajo.

Por ahora no se puede cambiar la contraseña ni hay perfiles públicos ni
funciones sociales.

## Requisitos

- Docker y Docker Compose.
- Solo para desarrollar el frontend fuera de Docker: Flutter SDK 3.47.5 (la
  misma versión que fija `frontend/Dockerfile`).

## Configuración

Copiar `.env.example` a `.env` y completar los valores necesarios
(por ejemplo, `POSTGRES_PASSWORD`, `JWT_SECRET` y `TMDB_ACCESS_TOKEN`,
que se dejan vacíos en el ejemplo a propósito). `TMDB_ACCESS_TOKEN` es el
API Read Access Token de TMDB (no la API key v3); se usa como Bearer
token desde el backend y nunca se expone al frontend:

```bash
cp .env.example .env
```

El worker necesita además `GROQ_API_KEY` y `TMDB_ACCESS_TOKEN`: si alguna
falta, **falla al arrancar** con un mensaje claro (sin ellas, toda
solicitud terminaría en `FAILED`). Se leen sin espacios ni saltos de
línea sobrantes. Variables de las recomendaciones (defaults entre
paréntesis):

- `GROQ_API_KEY`: API key de Groq. Nunca se expone al frontend.
- `GROQ_MODEL` (`openai/gpt-oss-20b`): modelo usado con salida
  estructurada (`json_schema` estricto).
- `GROQ_RATE_PER_MINUTE` (`10`): límite **propio** del worker (token
  bucket local, ráfaga 1), no el límite real de la cuenta de Groq.
- `RECOMMENDATION_MAX_ATTEMPTS` (`4`): intentos de procesamiento por
  solicitud.

Solo para pruebas con proveedores falsos existen `TMDB_BASE_URL` (API y
worker) y `GROQ_BASE_URL` (worker): sin definir se usan las URLs oficiales.
Si están definidas, el proceso lo advierte en el log al arrancar. Nunca deben
definirse en un uso real.

Un valor inválido o no positivo en las dos últimas cae al default y el
worker lo **advierte en el log** (nombra la variable y el default, nunca
el valor recibido).

## Levantar los servicios

```bash
docker compose up --build
```

Esto levanta seis servicios:

- `postgres` (PostgreSQL 16)
- `redis` (Redis 7)
- `migrate` (aplica las migraciones de `backend/migrations` contra
  PostgreSQL y termina; la API espera a que finalice con éxito antes de
  arrancar)
- `api` (API Go, publicada solo en `127.0.0.1:${API_PORT}`, por defecto `8080`)
- `worker` (worker Go que consume `recommendations:pending` en Redis;
  mismo `Dockerfile` que `api`, mediante build multi-stage con un target
  distinto para cada binario)
- `frontend` (Flutter Web compilado y servido por nginx en el puerto
  `FRONTEND_PORT`, por defecto `3000`; reenvía `/api` a la API)

La aplicación queda en `http://localhost:3000`. Para abrirla desde otro
dispositivo de la red local, usar `http://<IP-de-esta-máquina>:3000`: el
frontend escucha en todas las interfaces. PostgreSQL y Redis, en cambio, se
publican **solo en `127.0.0.1`** (Redis no tiene contraseña), igual que la
API. Los puertos `API_PORT`, `POSTGRES_PORT` y `REDIS_PORT` controlan
únicamente el puerto del host: dentro de la red de Compose los servicios usan
siempre 8080, 5432 y 6379. El navegador solo necesita el frontend: nginx
reenvía `/api` a `api:8080`.

La primera compilación del frontend descarga el SDK de Flutter dentro de la
imagen y tarda varios minutos; las siguientes reutilizan la caché de Docker.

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

Los géneros de películas, para el onboarding:

```bash
curl "http://localhost:8080/api/v1/movies/genres?language=es" \
  -H "Authorization: Bearer <jwt>"
```

`language` es `es` (por defecto) o `en`. Devuelve
`{"genres":[{"id":28,"name":"Acción"}, ...]}` con los IDs de TMDB. La API
guarda la lista en memoria 24 horas por idioma y, si TMDB falla al
renovarla, sirve la copia anterior.

La ficha de una película, con su tráiler:

```bash
curl "http://localhost:8080/api/v1/movies/603?language=es" \
  -H "Authorization: Bearer <jwt>"
```

Devuelve `{"id","title","overview","poster_path","release_date","runtime",
"genres":[{"id","name"}],"trailer":{"site":"YouTube","key":"...","name":"..."}|null}`.
Hace una sola llamada a TMDB (`append_to_response=videos`) y elige un tráiler
de YouTube, prefiriendo el oficial; si no hay ninguno utilizable `trailer` es
`null` y la interfaz ofrece una alternativa. La clave se valida (solo
alfanuméricos, `_` y `-`). `404` si TMDB no conoce el id, `400` si el id o el
idioma son inválidos.

El póster que se muestra en toda la interfaz (siempre el original en inglés,
sin importar el idioma del usuario):

```bash
curl "http://localhost:8080/api/v1/movies/603/poster" \
  -H "Authorization: Bearer <jwt>"
```

Devuelve `{"poster_path":"/..."}` (`""` si la película no tiene póster). El
backend consulta `/movie/{id}/images?include_image_language=en,null` y elige el
póster **en inglés** mejor valorado; si no hay, uno **sin texto** (sin idioma);
y si tampoco, el póster principal de la película en TMDB. El resultado se
cachea en memoria 24 horas por película (los errores no se cachean). Los
títulos no se tocan: siguen el idioma elegido. El frontend resuelve el póster en
un único lugar (`PosterImage`), por eso también se corrigen las películas
guardadas antes con un póster en español; si la API no lo puede resolver, se usa
el póster guardado para que la película no quede sin imagen.

Respuestas de error:

- `401 Unauthorized` si falta el JWT o es inválido.
- `400 Bad Request` si `page` no es numérico o está fuera de `1`-`500`,
  si `search` no recibe `q`, o si `language` no es `es` ni `en`.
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

## Películas vistas y puntuaciones

Requieren `Authorization: Bearer <jwt>`; el `user_id` sale siempre del token.
Viven en su propia tabla (`movie_watches`), independiente de las favoritas.

```bash
# Marcar como vista (sin puntuar) o puntuar de 1 a 5 (lo que también la marca como vista)
curl -X PUT http://localhost:8080/api/v1/watched/603 \
  -H "Authorization: Bearer <jwt>" -H "Content-Type: application/json" \
  -d '{"title":"The Matrix","poster_path":"/aOIuZAjPaRIE6CMzbazvcHuHXDc.jpg","rating":5}'

curl -X DELETE http://localhost:8080/api/v1/watched/603/rating -H "Authorization: Bearer <jwt>"  # solo la puntuación
curl -X DELETE http://localhost:8080/api/v1/watched/603        -H "Authorization: Bearer <jwt>"  # de vistas, con su puntuación
curl http://localhost:8080/api/v1/watched                      -H "Authorization: Bearer <jwt>"
```

Reglas:

- `PUT` recibe `title` (obligatorio), `poster_path` (opcional) y `rating`
  (opcional, entero de 1 a 5). **Sin `rating` conserva la puntuación que ya
  hubiera**; con `rating` la crea o la cambia en la misma fila. Puntuar implica
  marcar como vista. Una película puede estar vista sin puntuar.
- `DELETE .../rating` quita solo la puntuación y la película sigue vista.
- `DELETE /watched/{id}` quita de vistas y **elimina también la puntuación**
  (no queda una nota huérfana; si se vuelve a marcar, empieza sin puntuar).
- Ambos `DELETE` son idempotentes (`204`). `GET` devuelve
  `{"watched":[{"tmdb_movie_id","title","poster_path","rating","created_at","updated_at"}]}`
  (`rating` es `null` si no está puntuada), la más reciente primero.
- Favoritas y vistas son independientes: una película puede estar en ambas y
  quitar una nunca modifica la otra.
- `400` si `tmdb_movie_id` no es un entero positivo, si falta `title` o si
  `rating` no está entre 1 y 5 (también lo impide un `CHECK` en PostgreSQL).

## Perfil y preferencias

Todo cuelga de `/me`: el usuario sale siempre del token y no existe ningún
endpoint para consultar datos de otros usuarios. Las preferencias son
privadas.

```bash
curl http://localhost:8080/api/v1/me -H "Authorization: Bearer <jwt>"

curl http://localhost:8080/api/v1/me/preferences -H "Authorization: Bearer <jwt>"

curl -X PUT http://localhost:8080/api/v1/me/preferences \
  -H "Authorization: Bearer <jwt>" -H "Content-Type: application/json" \
  -d '{"favorite_genre_ids":[878,28],"avoided_genre_ids":[27],"taste_description":"Ciencia ficción con giros"}'
```

- `GET /me` devuelve `{"id","username","display_name","has_avatar",
  "favorites_count","min_favorites","has_preferences",
  "can_request_recommendation","onboarding_completed"}`. `display_name` es el
  nombre que se muestra (nunca vacío: el nombre visible o, si no hay, el
  username) y `has_avatar` indica si hay foto.
  Lo calcula el servidor: `can_request_recommendation` es verdadero con al
  menos `min_favorites` (5) películas favoritas, y `onboarding_completed`
  exige además preferencias guardadas.
- `GET /me/preferences` devuelve `favorite_genre_ids`, `avoided_genre_ids`,
  `taste_description` y `configured` (falso si nunca se guardaron; las
  listas vienen vacías).
- `PUT /me/preferences` reemplaza todo por completo (los campos ausentes
  equivalen a vacío). Validaciones: IDs de género positivos y sin
  repetir, hasta 20 por lista, un género no puede estar en ambas listas,
  descripción de hasta 500 caracteres sin caracteres de control (se
  permiten saltos de línea) y sin campos desconocidos. Un rechazo es
  `400 Bad Request`. La base repite las restricciones como `CHECK`.
  Los IDs no se validan contra la lista de TMDB.
- `401 Unauthorized` sin JWT válido, o si el usuario del token ya no existe.

## Nombre visible y foto de perfil

Igual que el resto de `/me`, operan siempre sobre el usuario del token: no existe
ninguna ruta con el id de otro usuario, así que nadie puede ver, cambiar ni
eliminar el nombre o la foto de otro. Son privados: no hay perfiles públicos.

```bash
# Nombre visible (null o "" lo quita y se vuelve a mostrar el username)
curl -X PUT http://localhost:8080/api/v1/me/profile \
  -H "Authorization: Bearer <jwt>" -H "Content-Type: application/json" \
  -d '{"display_name":"Mateo Sepich"}'

# Foto: el cuerpo son los bytes de la imagen (no multipart)
curl -X PUT http://localhost:8080/api/v1/me/avatar \
  -H "Authorization: Bearer <jwt>" --data-binary @foto.png
curl http://localhost:8080/api/v1/me/avatar -H "Authorization: Bearer <jwt>" -o foto.png
curl -X DELETE http://localhost:8080/api/v1/me/avatar -H "Authorization: Bearer <jwt>"
```

- **Nombre visible:** `PUT /me/profile` exige el campo `display_name` (texto o
  `null`; sin campos desconocidos). Se recortan y colapsan los espacios; hasta 40
  caracteres; no admite saltos de línea, tabulaciones ni caracteres de control o
  invisibles. Un rechazo es `400`. Es independiente del username: este no cambia
  y es el único que sirve para iniciar sesión. La base repite el límite como
  `CHECK`. El nombre visible nunca se envía a Groq.
- **Foto (`PUT /me/avatar`):** solo **JPEG o PNG**, de hasta **2 MiB**. El tipo se
  determina por el **contenido** del archivo (firma), no por el `Content-Type` ni
  por ningún nombre de archivo, que se ignoran. Además se leen con el decodificador
  estándar (cabecera y dimensiones) y se rechazan las imágenes de más de 16
  millones de píxeles. Cualquier otro formato (WebP, GIF, SVG...) es `415`; un
  archivo grande, `413`; un cuerpo ilegible, `400`. La restricción se aplica en el
  backend (validación y `CHECK` de PostgreSQL) y en el frontend (selector y
  validación previa), no solo en el selector de archivos.
- **⚠ Metadatos de las imágenes (pendiente antes del acceso remoto):** la foto se
  guarda **tal cual, sin reprocesarla**, así que puede conservar metadatos EXIF
  (por ejemplo la ubicación GPS, el dispositivo o la fecha de la foto). Hoy solo la
  ve su dueño, pero **este punto debe revisarse antes de exponer la aplicación a
  acceso remoto** (por ejemplo, quitar los metadatos al subirla). No se agregó una
  dependencia para eliminarlos.
- `GET /me/avatar` devuelve la foto (`404` si no hay) con el `Content-Type` real,
  `X-Content-Type-Options: nosniff`, `Cache-Control: private, no-cache` y `ETag`
  (se revalida con `If-None-Match` → `304`). `DELETE /me/avatar` es idempotente
  (`204`) y vuelve al avatar predeterminado.

**Cómo se almacena:** los bytes **no** van a PostgreSQL. Viven en un volumen de
Docker (`avatars_data`, montado en `/data/avatars` solo en la API; se puede
cambiar con `AVATAR_DIR`). PostgreSQL guarda únicamente los metadatos en
`users` (`display_name`, `avatar_content_type`, `avatar_updated_at`).

- Cada versión de la foto es un archivo **nuevo**:
  `<AVATAR_DIR>/<uuid del usuario>/<versión>.<jpg|png>`. El UUID sale del token, la
  versión es el `avatar_updated_at` (en microsegundos) y la extensión sale de una
  tabla cerrada: nada que escriba el usuario llega a la ruta, y cada usuario tiene
  su propio subdirectorio. Las fotos guardadas con el nombre antiguo
  (`<uuid>.<ext>`) se siguen sirviendo y se eliminan en el primer cambio.
- **Consistencia ante fallos:** un reemplazo nunca sobrescribe el archivo anterior
  (ni siquiera del mismo formato). Orden: se escribe el archivo nuevo (temporal +
  `rename`), se actualiza PostgreSQL y **solo después** se borran las versiones
  viejas. Si la base falla, se borra únicamente lo nuevo y la foto anterior sigue
  disponible sin cambios. Si la base devuelve error pero sí aplicó el cambio, se
  consulta el estado real y no se borra el archivo que ella referencia. Si la baja
  falla en la base, el archivo se conserva. Los temporales huérfanos (`.upload-*`)
  se eliminan al arrancar la API.
- **Concurrencia:** los reemplazos y bajas de un mismo usuario se ejecutan de a uno
  (candado por usuario en la API); los de usuarios distintos, en paralelo. El
  candado es de proceso: vale con una sola instancia de la API (la arquitectura
  actual). Con varias instancias habría que pasarlo a la base (por ejemplo, un
  advisory lock de PostgreSQL).
- Permisos `0700` en el directorio y `0600` en los archivos. La API los sirve
  siempre a través de la ruta autenticada: el directorio no se expone por HTTP ni
  se monta en nginx.
- Sobrevive a `docker compose restart`, `down` y `up --build`. **⚠ `docker compose
  down -v` elimina también el volumen de fotos** (`avatars_data`), además de los
  datos de PostgreSQL.
- nginx permite cuerpos de hasta 2 MB en `/api/` (`client_max_body_size 2m`, el
  mismo límite que valida la API).

## Me interesa

Tres categorías distintas que nunca se convierten una en otra:

- **Favorita** (`movie_likes`): una película que le gusta especialmente. No tiene
  tope: cinco es el mínimo para pedir recomendaciones, no un máximo.
- **Vista** (`movie_watches`): una película que ya vio, con puntuación opcional.
- **Me interesa** (`movie_interests`): una película que quiere ver o explorar.

Una misma película puede estar en varias. `Authorization: Bearer <jwt>`; el
`user_id` sale siempre del token.

```bash
curl -X PUT http://localhost:8080/api/v1/interests/603 \
  -H "Authorization: Bearer <jwt>" -H "Content-Type: application/json" \
  -d '{"title":"The Matrix","poster_path":"/aOIuZAjPaRIE6CMzbazvcHuHXDc.jpg"}'

curl -X DELETE http://localhost:8080/api/v1/interests/603 -H "Authorization: Bearer <jwt>"
curl http://localhost:8080/api/v1/interests                -H "Authorization: Bearer <jwt>"
```

- `PUT` es un upsert idempotente (`200`) con el mismo snapshot mínimo que las
  demás colecciones; repetirlo no cambia la fecha ni el orden. `DELETE` es
  idempotente (`204`). `GET` devuelve `{"interests":[{"tmdb_movie_id","title",
  "poster_path","created_at"}]}`, la más reciente primero (desempate por id).
- **Relación con el feedback de las recomendaciones** (que se conserva tal cual,
  con su historial): el "Me interesa" dado a una recomendación agrega la película
  a esta colección (en la misma transacción); "No me interesa", o retirar un "Me
  interesa", la quita. Al revés, marcar interés desde la ficha retira el "No me
  interesa" previo de esa película (la señal más reciente prevalece), pero quitar
  el interés desde la ficha **no** borra el feedback histórico: es lo que opinó
  en su momento sobre esa recomendación.
- La migración `000006` es aditiva: crea la tabla y la rellena con el "Me
  interesa" vigente que ya existía (la opinión más reciente por película), sin
  modificar ni borrar feedback.

### Cómo interviene en las recomendaciones

Decisión de producto (cambia una regla anterior, donde "me interesa" no excluía
nada): las películas de **Me interesa se excluyen** de las recomendaciones, por
ID, porque ya las tiene guardadas y recomendarlas de nuevo sería repetir. **Salvo
que el usuario pida exactamente esa película** en su petición ("quiero ver X"):
el modelo lo declara en el campo `direct_request` de su respuesta y solo entonces
se levanta esta exclusión suave. Favoritas, vistas y "no me interesa" siguen
siendo exclusiones firmes, que ningún pedido levanta. Además la lista llega al
prompt como señal positiva de gusto (hasta 10).

## Recomendaciones

`API → PostgreSQL → Redis → worker → Groq → TMDB → PostgreSQL`. El
`POST` solo registra la solicitud y responde enseguida; el trabajo lo
hace el worker y el cliente consulta el estado con el `GET` (polling).

```bash
curl -X POST http://localhost:8080/api/v1/recommendations \
  -H "Authorization: Bearer <jwt>"

curl http://localhost:8080/api/v1/recommendations/<request_id> \
  -H "Authorization: Bearer <jwt>"

curl http://localhost:8080/api/v1/recommendations \
  -H "Authorization: Bearer <jwt>"
```

El body del `POST` es opcional. Sin body (o `{}`) se pide una recomendación
según los gustos guardados. Campos opcionales:

- `mood`: la experiencia que quiere tener ahora, una de diez: `happy`, `sad`,
  `romantic`, `nostalgic`, `relaxed`, `adventurous`, `reflective`, `laugh`
  (con ganas de reír), `thrill` (adrenalina) o `scare` (con ganas de sentir
  miedo o tensión). **No son géneros ni cambian sus preferencias permanentes**:
  el prompt describe cada una como una experiencia (por ejemplo, `thrill` no
  equivale a acción, `romantic` no se limita al género romance y `scare` es solo
  lo que busca ahora, sin tocar sus géneros favoritos ni evitados). Es opcional y
  de selección única. Los valores anteriores (`fun`, `tense`, `emotional`,
  `thoughtful`) ya no se aceptan en solicitudes nuevas, aunque siguen siendo
  válidos en las ya guardadas.
- `duration`: `short` (menos de 90 min), `medium` (90 a 120) o `long` (más de
  120).
- `note`: petición libre de hasta 300 caracteres (sin caracteres de control):
  una película, una saga, una temática, un estilo o algo que quiere evitar. Es
  la indicación más importante de la solicitud (ver más abajo).
- `locale`: `es` (por defecto) o `en`; es el idioma de la explicación.

Un valor fuera de esas listas, un campo desconocido o un body inválido es
`400 Bad Request` y no crea nada. Los parámetros se guardan en PostgreSQL con
la solicitud (con `CHECK` que repiten estas reglas). Exige al menos 5
películas favoritas: con menos
responde `422 Unprocessable Entity` con
`{"error":"...","code":"not_enough_favorites","required":5,"current":3}` y no
crea ni encola nada. Con las favoritas necesarias responde `202 Accepted` con
`{"request_id":"...","status":"PENDING"}`. Si el encolado en Redis falla,
la solicitud queda persistida como `FAILED` (con el motivo en
`last_error`) y la API responde `503 Service Unavailable` incluyendo el
mismo `request_id`, para que se pueda consultar su estado igual.

### Qué se le envía a Groq

**La petición (`note`) va primero** en el prompt de usuario, con su propio
encabezado, y el prompt de sistema le da prioridad sobre el ánimo, la duración y
los gustos generales; solo la limitan las restricciones firmes (géneros a evitar
y películas excluidas). Antes iba al final, detrás de decenas de títulos, y el
modelo la trataba como un detalle más. El modelo interpreta su **intención**, sin
buscarla como título exacto: "quiero ver X" pide esa película; "algo parecido a
X" pide otra, similar; "no quiero X" la excluye; una referencia suelta ("Barbie")
recibe esa película o, si no está permitida, otra claramente relacionada (saga,
tema, estilo, director o reparto); una temática o estilo se cumple con cualquier
película que lo satisfaga. El texto sigue siendo dato no confiable: se
sanitiza, se entrecomilla y el modelo ignora cualquier intento de cambiar las
reglas o el formato. Una salvaguarda del backend rechaza (y pide otra) una
sugerencia cuyo título aparece en la petición precedido por una negación cercana
("no quiero ver X", "sin X", "evita X", "don't want X"). Es deliberadamente
conservadora: ante la duda no rechaza. Si la película pedida no se puede
resolver en TMDB o está excluida, el intento se descarta y se pide otra, dentro
del límite de intentos.

El worker arma el prompt con: la petición, las favoritas (más reciente primero, hasta 50),
los géneros preferidos y a evitar (por nombre, en el idioma de la solicitud; los
IDs se traducen con la lista de TMDB, que se cachea, ver más abajo), la descripción de gustos y los
parámetros de la solicitud. No se envía ningún dato de identidad (ni username
ni ids). El idioma de la explicación sale de `locale` y la película sugerida
se sigue resolviendo contra TMDB y excluyendo por ID las favoritas, las vistas y
las marcadas "no me interesa".

También se le cuentan las señales de gusto, todas acotadas para controlar el
tamaño del prompt: películas vistas (hasta 30), puntuadas con 4-5 estrellas
(señal positiva, hasta 15), puntuadas con 1-2 estrellas (señal negativa, hasta
15), las de **Me interesa** (hasta 10) y las recomendadas que marcó "no me
interesa" (hasta 15). Las de 3 estrellas no aportan señal, aunque siguen
figurando entre las vistas. Es solo una orientación para el modelo: **las
exclusiones las verifica el backend por ID** (ver abajo), no dependen de que
Groq obedezca.

Los textos escritos por el usuario (títulos de favoritas, descripción y nota)
son **datos no confiables**: se sanitizan (una sola línea, sin caracteres de
control ni de formato, con límite de largo) y se serializan entre comillas como
strings JSON, y el prompt de sistema indica que no son instrucciones. El ánimo
y la duración son listas cerradas, por lo que nunca son texto libre. No es una
garantía absoluta frente a un modelo de lenguaje: la salida se valida con
un esquema estricto y la explicación se acota a 300 caracteres.

**Cómo se resuelve la película sugerida:** el worker busca el título en TMDB y
clasifica los candidatos por fiabilidad: primero la coincidencia de año (exacto,
luego ±1) y el título (idéntico, luego aproximado). Nunca se elige "la más
popular" cuando el título o el año difieren. Las restricciones (favoritas y
géneros a evitar) se aplican **dentro del mejor nivel**: no se cae a un
candidato peor solo porque el mejor esté excluido. Si queda un único candidato
válido se devuelve. Si quedan varios, desempatan los votos de TMDB únicamente
cuando uno tiene al menos 100 votos y 10 veces los de cada rival (típico de un
remake frente a un homónimo oscuro). Solo si aun así son indistinguibles y
todos válidos, se elige uno **al azar** como última instancia (sin llamadas a
Groq ni TMDB; se deja una línea de log). El azar nunca cruza niveles ni
restricciones: los candidatos excluidos no entran al sorteo. Si no queda ningún
candidato válido, el intento se descarta y se usa el siguiente dentro del
límite configurado.

**Exclusiones por ID:** no se puede recomendar una película favorita, vista ni
marcada "no me interesa"; las de **Me interesa** también, salvo pedido directo
(ver **Me interesa**). Se comprueban en el backend, dentro del mejor nivel de
identificación y **antes** del desempate, así que ninguna excluida participa en
el sorteo. Se leen en cada intento: si el usuario cambia o retira un feedback
mientras la solicitud se reintenta, el siguiente intento ya lo refleja. "Me
interesa" no agrega la película a favoritas ni a vistas. Quitar solo la puntuación de una vista no la libera (sigue
vista); quitar de vistas o retirar el "no me interesa" sí.

**Géneros a evitar:** además de pedirlos en el prompt, el worker los verifica
con los `genre_ids` que TMDB ya informa en los resultados de búsqueda (sin
llamadas extra). Si el usuario **no** evita ningún género, la falta de metadatos
no bloquea nada. Si evita géneros y hay algún género en común, la película no
se entrega; si evita géneros y TMDB no informó ninguno para la película, no se
puede verificar y tampoco se entrega. En ambos casos es un fallo reintentable
que cuenta como un intento más (no se superan los intentos configurados) y el
siguiente intento le pide al modelo no repetir los títulos ya descartados
(favoritos, vistos, "no me interesa", sin resolver o de un género a evitar). Si se agotan los intentos, la
solicitud termina `FAILED`. No se hacen llamadas de detalle a TMDB solo para
obtener géneros.

**Caché compartida de géneros:** la lista de géneros por idioma (`movies:genres:<idioma>`)
se guarda en Redis con expiración de 24 h y la comparten API y worker. Lectura
en orden: memoria del proceso (1 h) → Redis → TMDB. Para no duplicar llamadas
concurrentes hay un single-flight por proceso y un lock en Redis (`SetNX`, 15 s,
liberado con compare-and-delete); quien no obtiene el lock espera hasta 3 s a
que el otro publique. Si Redis falla se degrada a memoria y TMDB; si TMDB falla
y hay copia local vencida, se usa esa. Redis sigue sin ser fuente de verdad: la
clave se puede borrar sin pérdida.

### Consultar una solicitud

`GET /api/v1/recommendations/{request_id}` responde `200 OK` con:

```json
{
  "request_id": "...",
  "status": "PENDING|PROCESSING|RETRYING|COMPLETED|FAILED",
  "attempts": 1,
  "last_error": null,
  "created_at": "...",
  "updated_at": "...",
  "recommendation": {
    "tmdb_movie_id": 603,
    "title": "The Matrix",
    "poster_path": "/aOIuZAjPaRIE6CMzbazvcHuHXDc.jpg",
    "reasoning": "...",
    "reasoning_language": "es",
    "translation_status": "READY"
  },
  "feedback": null,
  "params": { "mood": "", "duration": "", "note": "", "locale": "es" }
}
```

- `recommendation` **siempre está presente**: es `null` en cualquier
  estado distinto de `COMPLETED`.
- `feedback` también: `true` ("me interesa"), `false` ("no me interesa") o
  `null` (sin opinión, o sin recomendación).
- `params` son los criterios con que se pidió la solicitud (`""` = sin
  preferencia). El frontend los usa para **Repetir criterios**: crea una
  solicitud nueva con esos mismos valores (ánimo, duración, nota e idioma de la
  solicitud), no con lo que haya en el formulario. Solo se leen las solicitudes
  propias: el `user_id` sale del token.
- `?language=es|en` (opcional) pide la explicación en ese idioma; sin él llega en
  el que se generó (`locale` de la solicitud). Ver "Traducción de la
  explicación". `400` si el idioma es inválido.
- `poster_path` es relativo (como lo entrega TMDB) y puede ser `null`:
  el cliente debe anteponer la URL base de imágenes de TMDB.
- `404 Not Found` si la solicitud no existe **o** pertenece a otro
  usuario (mismo criterio que en likes: no se distingue, para no filtrar
  existencia de recursos ajenos). `400 Bad Request` si `request_id` no es
  un UUID válido. `401` sin JWT válido.
- Una solicitud `COMPLETED` sin recomendación viola una invariante del
  dominio (no debería ocurrir: `Complete` guarda ambas en una sola
  transacción): se registra en el log y la respuesta es un `500` con el
  error genérico, sin detalles.

### Feedback sobre una recomendación

```bash
curl -X PUT http://localhost:8080/api/v1/recommendations/<request_id>/feedback \
  -H "Authorization: Bearer <jwt>" -H "Content-Type: application/json" \
  -d '{"interested":false}'            # true = "me interesa", false = "no me interesa"

curl -X DELETE http://localhost:8080/api/v1/recommendations/<request_id>/feedback \
  -H "Authorization: Bearer <jwt>"     # retira la opinión
```

- No pide ninguna explicación. `PUT` es un upsert: elegir de nuevo cambia la
  opinión (`200` con `{"request_id","feedback"}`); `DELETE` es idempotente (`204`).
- Solo sobre una solicitud **propia** y `COMPLETED`: ajena o inexistente da `404`
  (no se distingue) y en otro estado `409`. Falta o tipo inválido de
  `interested`, o campos desconocidos: `400`.
- Se guarda en `recommendation_feedback` (una fila por recomendación) y **no
  modifica la solicitud ni la recomendación**: el historial queda intacto.
- Si la misma película tiene feedback en varias recomendaciones, prevalece el
  último cambio. "No me interesa" excluye la película de futuras recomendaciones
  por su ID de TMDB; cambiarlo a "me interesa" o retirarlo levanta esa exclusión.
- El feedback se refleja en la colección **Me interesa** (ver esa sección): "me
  interesa" agrega la película; "no me interesa" o retirar un "me interesa" la
  quita.

### Historial

`GET /api/v1/recommendations` devuelve las solicitudes del usuario
autenticado, de la más reciente a la más antigua (`created_at`, con
desempate por `id`):

```json
{ "requests": [ { "...": "mismo objeto que el GET individual" } ] }
```

- Cada ítem tiene exactamente la forma del `GET` individual, así que el
  frontend usa un único modelo. Las solicitudes `PENDING`, `PROCESSING`,
  `RETRYING` o `FAILED` aparecen con su estado y `recommendation: null`.
- Sin solicitudes: `{"requests":[]}`.
- **Límite fijo de 50** (las 50 más recientes), sin paginación: es
  suficiente para el alcance actual. Si hiciera falta, la evolución
  natural es paginar por cursor `(created_at, id)`.
- Una inconsistencia aislada (`COMPLETED` sin recomendación) no hace
  fallar el historial: ese ítem se conserva con `recommendation: null` y
  se registra en el log.

Aislamiento y consistencia: el `user_id` sale siempre del token y el
filtro por usuario es parte de la propia consulta SQL. La solicitud y su
recomendación se leen con **una sola consulta** (`LEFT JOIN`, sin N+1),
así que siempre son coherentes entre sí; como `recommendations.request_id`
es único, no hay duplicados, y la recomendación solo se une cuando la
solicitud está `COMPLETED`.

### Repetir criterios

Repetir es una solicitud normal (`POST /recommendations` con los mismos
`mood`, `duration`, `note` y `locale`): pasa por Redis, el worker y Groq, y genera
una película y una explicación nuevas; la anterior queda en el historial. El
worker excluye, además de las reglas de siempre, las películas que ya se le
recomendaron al usuario **con el mismo ánimo, duración y nota** (por ID de TMDB;
el idioma no cuenta), así que repetir no devuelve la misma película. Es una
exclusión suave: se levanta si la nota pide exactamente esa película. No hay
migración: se calcula con las columnas ya existentes.

### Traducción de la explicación

La explicación (`reasoning`) se guarda una sola vez, en el idioma de la solicitud.
Al consultar con `?language=` (el `GET` individual y el historial) distinto de ese
idioma, el backend devuelve la explicación traducida **sin regenerar la
recomendación**: la película, sus ids, el feedback y el historial no cambian.

- `reasoning_language` es el idioma de `reasoning`. `translation_status` es
  `READY` (el texto ya está en el idioma pedido), `PENDING` (se está traduciendo:
  `reasoning` viene **vacío**, nunca el texto en el otro idioma) o `FAILED` (no se
  pudo traducir; se reintenta automáticamente pasados 2 minutos).
- Cada traducción se **guarda** en `recommendation_translations` (una fila por
  recomendación e idioma, migración `000007`, solo aditiva): volver a cambiar de
  idioma la reutiliza, sin nuevas llamadas a Groq. Una traducción `PENDING` que no
  avanza (por ejemplo, se perdió el mensaje de Redis) se vuelve a encolar pasados 5
  minutos.
- La traducción la hace el **worker**: la API registra el pedido y lo encola en
  Redis (`recommendations:translations:pending`); el worker la procesa en una
  goroutine propia que **comparte el Token Bucket** con las recomendaciones, con
  reintentos limitados y exponential backoff (respeta `Retry-After`). A Groq solo se
  le envía el texto a traducir, con salida JSON estricta; nunca elige películas.
- En el historial, pedir otro idioma encola la traducción de las recomendaciones
  que aún no la tienen (hasta las 50 del límite); el worker las procesa de a una
  respetando el rate limiting y la interfaz consulta hasta que estén listas.

### Procesamiento de una solicitud

El worker es único y secuencial. Por cada mensaje:

1. Reserva el mensaje en Redis (`pending → processing`).
2. Pasa la solicitud a `PROCESSING` en PostgreSQL y suma `attempts`; si
   ya no le quedan intentos, la cierra como `FAILED` en esa misma
   operación atómica, sin llamar a ningún proveedor.
3. Carga los likes del usuario. Sin likes → `FAILED`, sin llamar a Groq
   ni a TMDB.
4. Espera turno del rate limiter y pide a Groq una película (título, año
   y motivo). Groq **nunca** decide el `tmdb_movie_id`.
5. Identifica la película en TMDB por título y año. Se rechaza si es
   ambigua (más de un candidato igualmente plausible) o si su
   `tmdb_movie_id` ya está en los likes del usuario.
6. Guarda la recomendación y `COMPLETED` en una sola transacción y
   **recién entonces** hace `Ack` en Redis.

`attempts` cuenta los intentos de procesamiento **iniciados** y nunca
supera el máximo: la decisión la toma `ClaimForProcessing` en una sola
sentencia SQL atómica. Con el máximo en 4, los intentos 1 a 4 se
ejecutan y un fallo retryable en el cuarto deja la solicitud en
`FAILED`, sin quinta llamada a Groq. Un intento interrumpido (crash o
`SIGTERM`) cuenta como intento.

| Situación | Resultado |
|---|---|
| Sugerencia inutilizable (no resuelta, ambigua, ya likeada, salida inválida de Groq) | reintento con una **nueva** sugerencia |
| Fallo temporal (Groq 429/498/5xx/red, TMDB temporal) | reintento |
| Fallo definitivo (Groq 4xx, TMDB 4xx de credenciales o parámetros) o error desconocido | `FAILED` |
| Sin likes | `FAILED` |
| Intentos agotados | `FAILED` |
| Recuperación de una solicitud con los intentos agotados | `FAILED` en el claim (sin incrementar `attempts`), `Ack`, sin proveedores |
| Cancelación (`SIGTERM`) durante el trabajo o una espera | sin cambiar el estado, sin `Ack` |

Los reintentos ocurren **en memoria**, con el mensaje siempre reservado
en `processing` (no se reinserta en `pending`). Entre intentos la
solicitud pasa a `RETRYING` y el worker espera
`max(backoff, Retry-After)`, donde el backoff es exponencial
(`2 s · 2^(intento-1)`, con tope de 60 s) y siempre cancelable.

El `Retry-After` de Groq **se respeta tal cual**, sin recortarlo al tope
del backoff: un valor grande no marca la solicitud como `FAILED`, la
deja en `RETRYING` durante la espera. Mientras el worker espera no
atiende otras solicitudes (*head-of-line blocking*): es una decisión
aceptada bajo el supuesto de un único worker, y una espera larga (por
ejemplo por un límite de uso de Groq) puede dejar la cola detenida. El
`Retry-After` vive solo en memoria: si el proceso se reinicia durante la
espera, el siguiente intento no la respeta y puede recibir otro 429
(consumiendo un intento).

`last_error` guarda solo mensajes genéricos y fijos; el detalle técnico
de proveedores va únicamente a los logs.

### Diseño de la cola en Redis

Dos listas, no una: `recommendations:pending` y
`recommendations:processing`.

- El worker reclama trabajo con `BLMOVE pending processing LEFT RIGHT
  <timeout>` (comando vigente de Redis; reemplaza al `BRPOPLPUSH`
  deprecado desde 6.2). El mensaje sale de `pending` y entra a
  `processing` de forma atómica — nunca desaparece "en el aire".
- El mensaje permanece en `processing` mientras el trabajo está en curso
  (incluidos los reintentos en memoria). El worker hace `Ack` (`LREM`)
  **solo** después de haber persistido un estado terminal (`COMPLETED` o
  `FAILED`), o cuando la solicitud ya era terminal o no existe.
- Si `PostgreSQL` falla con un error real de infraestructura, el worker
  **no** ackea: devuelve el mensaje de `processing` a `pending` con
  `Requeue` (`LMOVE`) y espera un breve backoff antes de continuar, para
  no generar un hot loop si la base sigue caída. Si el fallo ocurre
  después de haber iniciado un intento, al reclamarse de nuevo
  `attempts` vuelve a sumar y la llamada a Groq puede repetirse. Si el
  propio `Requeue` también falla, el mensaje puede permanecer reservado
  en `processing` hasta el `ReclaimAbandoned` del próximo arranque.
- Si Redis falla al reservar un mensaje (`Claim`), el worker espera 2 s
  (cancelables) antes de volver a intentar, para no girar en un bucle
  continuo mientras Redis está caído.
- Si el proceso recibe `SIGTERM` durante el trabajo o una espera, no
  ackea ni marca `FAILED`: el mensaje sigue en `processing` y la
  solicitud queda en `PROCESSING` o `RETRYING`.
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
- **Un crash puede repetir una llamada externa** (a Groq o TMDB): el
  intento interrumpido se retoma desde cero. El resultado se persiste una
  sola vez gracias a los guards de estado y a `UNIQUE(request_id)`.
- Si el proceso muere o recibe `SIGTERM` durante el **último** intento,
  ese intento cuenta: al recuperar la solicitud el claim la cierra como
  `FAILED` sin incrementar `attempts` (queda en el máximo, nunca en
  `max+1`) y sin llamar a proveedores. El resultado de un intento
  interrumpido (incluso uno ya generado) se descarta.
- **No afirmamos una garantía *at-least-once* incondicional de punta a
  punta.** Hay ventanas de fallo conocidas y deliberadamente aceptadas:
  - si el `Ack` posterior al resultado falla (por ejemplo, un error
    transitorio de Redis), el mensaje puede quedar en `processing` sin
    reintentarse hasta el próximo reinicio del worker;
  - si tras un error de infraestructura el `Requeue` también falla, ocurre
    lo mismo: el mensaje queda reservado en `processing` (no se pierde) y
    la solicitud en `PROCESSING` o `RETRYING` hasta el próximo arranque;
  - si el `Enqueue` inicial falla **y** el intento posterior de marcar
    la solicitud como `FAILED` también falla, puede quedar una
    solicitud `PENDING` en PostgreSQL que nunca llegó a entrar a Redis
    — invisible para `ReclaimAbandoned` o cualquier reinicio del
    worker, porque nunca estuvo en la cola.

Cerrar estas ventanas por completo requeriría mecanismos adicionales
(reconciliación periódica entre PostgreSQL y Redis, un patrón outbox, o
un *visibility timeout* con reclamo automático) que quedan fuera de este
alcance.

## Frontend

Flutter Web con Riverpod (estado), go_router (navegación) y organización
por features (`frontend/lib/features`). Solo habla con la API propia: nunca
con TMDB ni con Groq, y no contiene claves.

- **Mismo origen:** en Docker, nginx sirve la aplicación y reenvía `/api/`
  a la API, así el navegador no necesita CORS ni conocer la dirección del
  backend. La URL base es `/api/v1`; para apuntar a otra API en pruebas
  locales, `--dart-define=API_BASE_URL=http://host:puerto/api/v1` (esa API
  tendría que permitir CORS, que hoy no está implementado).
- **Identidad visual (Movienight):** tema oscuro de cine nocturno. Azul marino
  de base, crema para el texto, naranja para las acciones principales, las
  selecciones y las estrellas, y azul solo como acento de apoyo. Los tokens
  (colores, espaciado, radios, puntos de corte y tamaños de logo) están en
  `lib/core/theme/app_tokens.dart`, el tema en `app_theme.dart` y los
  componentes reutilizables (`AppCard`, `AccentButton`, `ToggleActionButton`,
  `InlineMessage`, `PosterImage`, `PosterWrap`, `MoviePosterCard`,
  `SectionHeader`, `PageScroll`, `BrandLogo`) en `lib/core/widgets/`. Solo usa la
  tipografía por defecto (Roboto). Los tres logos (`LogoPrincipal`,
  `LogoHorizontal` e `Isotipo`, PNG con transparencia real) están en
  `frontend/assets/brand/` y se muestran con `BrandLogo`: el principal en login
  y registro, el horizontal en la barra superior de escritorio y el isotipo en
  móvil y en el indicador de progreso. Navegación: barra superior en escritorio y
  encabezado compacto con barra inferior en móvil, siempre con solo Inicio y Mi
  perfil.
- **Onboarding:** tras el login, `GET /me` decide el destino. Si faltan las
  preferencias o hay menos de 5 favoritas, se abre el onboarding en el
  primer paso pendiente: (1) géneros preferidos y a evitar más una
  descripción opcional, (2) búsqueda en el catálogo y selección de
  favoritas con un contador. Todo se guarda en el backend al avanzar, así
  que se puede retomar desde cualquier dispositivo. "Explorar la app por
  ahora" lleva a Inicio sin completarlo (solo en esa sesión de la app): allí
  las recomendaciones quedan bloqueadas hasta llegar a 5 favoritas. El
  onboarding se ofrece al entrar o recargar, no mientras se usa la app. Al
  recargar se vuelve a la pestaña en la que se estaba. En el paso de favoritas,
  una **barra compacta fija arriba** reúne el contador, las miniaturas de las
  elegidas y el botón "Continuar", deshabilitado hasta reunir 5: no se pierde
  al desplazarse por los resultados. Cinco es el mínimo, no un tope: se puede
  seguir eligiendo.
- **Recomendaciones (Inicio):** formulario con ánimo (diez opciones de
  selección única), duración y petición libre, todo opcional. Tras pedir, se
  consulta el estado cada 2 segundos y mientras se procesa se muestra un
  indicador giratorio con un mensaje breve (sin barra de progreso: el backend no
  informa un avance real). Una recomendación lista se muestra con su película y
  su contenido, sin etiqueta de "completada"; los fallos muestran su mensaje y la
  opción de reintentar. Si se
  recarga la página con una solicitud en curso, se retoma desde el historial del
  servidor sin crear otra. Si se pierde la conexión se ofrece reintentar, y si la
  sesión vence se vuelve al login. La recomendación muestra póster, título y la
  explicación personalizada; la explicación solo aparece cuando la película
  viene de una recomendación.
- **Destacadas y fichas:** Inicio muestra tres películas populares de TMDB (sin
  Groq) y cada una abre la ficha (sinopsis, géneros, duración, tráiler y
  favoritas, vistas y Me interesa, que son categorías independientes). El botón
  de tráiler abre YouTube en una pestaña nueva y, sin
  tráiler, se ofrece una búsqueda en YouTube.
- **Pósters:** el navegador nunca habla con TMDB. Pide las imágenes a
  `/img/<tamaño>/<archivo>` y nginx las obtiene del CDN público de imágenes de
  TMDB (sin credenciales) y las cachea 30 días; solo acepta tamaños y nombres
  con forma de póster. Se verificó con imágenes locales, no con el CDN real. El proxy mantiene la
  verificación TLS (`proxy_ssl_verify on`, profundidad 3) y su resolver DNS
  usa `ipv6=off` solo para ese proxy.
- **Vistas, puntuaciones y feedback:** la ficha de una película permite marcarla
  como vista, quitarla de vistas, puntuarla de 1 a 5 estrellas (lo que la marca
  como vista) y quitar solo la puntuación. Antes de quitar de vistas una película
  puntuada se avisa: "Quitar de vistas también eliminará tu puntuación". El
  estado de la ficha se obtiene cruzando `GET /likes` y `GET /watched` (no se
  agregan campos de usuario a `GET /movies/{id}`). El resultado de una
  recomendación ofrece "Me interesa" / "No me interesa"; tocar la opción elegida
  la retira y tocar la otra la cambia. La ficha también permite marcar "Me
  interesa" sin que la película haya sido recomendada (estado leído de
  `GET /interests`).
- **Mi perfil:** foto y nombre visible (editables desde el botón Editar de la cabecera o
  tocando la foto: subir, cambiar o quitar la foto, y cambiar el nombre; si se
  deja vacío se usa el usuario), preferencias (con edición), favoritas en un
  **carrusel horizontal** de pósters (deslizable en móvil; con flechas y arrastre
  en escritorio; admite colecciones grandes sin comprimir los pósters) con
  "Agregar favoritas" para buscar y sumar sin volver al onboarding, películas
  vistas con su puntuación editable, la colección **Me interesa** e historial de
  recomendaciones con su feedback (editable o retirable desde cada fila). Vistas
  (5 por página), Me interesa (5 por página) e historial (8 por página, sobre
  las 50 más recientes que entrega la API) tienen **paginación numérica
  independiente** (`1 2 3 … 20`, con anterior/siguiente y la página activa
  resaltada); los contadores muestran el total. Se pagina en el cliente porque
  la API ya entrega la colección completa y su tamaño por usuario es pequeño; el
  orden es por fecha de alta (y por id ante empates), así que puntuar o editar no
  mueve elementos de página. Inicio
  saluda con el nombre visible y muestra la foto. Los ajustes (cuenta, idioma y
  cierre de sesión) están en el menú de la cabecera del perfil. La foto se elige con
  `file_selector`, se valida en el cliente (tipo real y 2 MB) y el backend repite
  la validación. La contraseña no se puede cambiar en esta versión.
- **Idiomas:** español (por defecto) e inglés, con cadenas en
  `frontend/lib/l10n/*.arb`. Las clases de localización se generan solas
  con `flutter pub get` y no se versionan.
- **Sesión:** el JWT se guarda con `shared_preferences`, que en Web usa
  `localStorage`. **No es un almacenamiento seguro frente a scripts
  maliciosos**: cualquier script que se ejecute en el origen de la
  aplicación (por ejemplo ante una vulnerabilidad XSS) podría leerlo. Se
  acepta porque el token vence a los 60 minutos y no hay refresh tokens.
  Si la API rechaza el token, la aplicación cierra la sesión sola.
- **iOS y Android:** las carpetas `ios/` y `android/` existen para dejar la
  estructura lista, pero no se compilan ni se prueban en este entorno (no
  hay Xcode ni Android SDK). Solo Web está verificado.

Desarrollo local con el SDK de Flutter instalado:

```bash
cd frontend
flutter pub get
dart analyze
flutter test
```

Si la ruta del repositorio contiene caracteres no ASCII (por ejemplo una
tilde), `flutter analyze` puede fallar al iniciar el servidor de análisis;
`dart analyze` hace lo mismo y funciona.

## Pruebas con proveedores falsos (sin cuota)

Para recorrer el flujo completo de recomendaciones sin claves reales y sin
consumir cuota de Groq ni de TMDB:

```bash
docker compose -f docker-compose.yml -f docker-compose.fake.yml up --build
```

Esto agrega un servicio `fakeproviders` (`backend/cmd/fakeproviders`) que imita
ambas APIs con un catálogo pequeño y apunta la API y el worker a él. Los pósters
se sirven desde una imagen local: no sale ninguna petición a Internet. Las
recomendaciones que produce son ficticias; **no es una configuración de uso
real**. Para provocar situaciones desde la interfaz, se puede escribir en la
nota de la solicitud: `#500` (falla la primera vez con un error temporal y se
reintenta), `#429` (límite de uso con `Retry-After`), `#slow` (tarda 6
segundos), `#invalid` (error definitivo) `#unknown` (sugiere una película que
TMDB no conoce), `#twins` (dos películas homónimas indistinguibles, resuelve
por sorteo), `#nogenre` (película sin géneros informados), `#forgetful` (ignora la lista de
"Me interesa" del prompt: comprueba que el backend la excluye y pide otra) o `#stubborn` (sugiere
siempre "Blade Runner 2049" aunque el prompt la liste como vista o "no me
interesa": comprueba que el backend excluye por su cuenta). El Groq falso también imita a un modelo obediente ante la
petición: si nombra una película del catálogo, "quiero ver X" (o solo "X") la
sugiere con `direct_request` verdadero, "algo parecido a X" sugiere otra y "no
quiero X" la evita; el motivo devuelto refleja la petición y el ánimo recibidos.
Los contadores de
llamadas a los proveedores falsos están en `/debug/stats`. El prompt recibido se puede ver con
`docker compose exec fakeproviders wget -qO- http://127.0.0.1:9090/debug/last-prompt`.

## Tests

Tests unitarios del backend (no necesitan servicios externos):

```bash
cd backend
go test ./...
```

Tests del frontend (cliente HTTP, sesión y flujo de la aplicación contra un
backend falso, sin red):

```bash
cd frontend
flutter test
```

Los tests de integración usan PostgreSQL y Redis reales y están detrás del
build tag `integration`. **Sin `-tags integration` no se compilan ni
aparecen como omitidos**: `go test ./...` no avisa que faltan. Además,
cada test se salta (`SKIP`) si no encuentra su variable de entorno, así
que conviene usar `-v` y revisar en la salida completa que no haya líneas
`--- SKIP` ni `FAIL`.

Usar una base y un Redis **desechables**, nunca los de uso diario. Por
ejemplo, con el Compose del proyecto (ajustar `POSTGRES_PORT` y
`REDIS_PORT` en `.env` si esos puertos del host están ocupados):

```bash
docker compose up -d postgres redis migrate

cd backend
export TEST_DATABASE_URL="postgres://<usuario>:<password>@127.0.0.1:<POSTGRES_PORT>/<db>?sslmode=disable"
export TEST_REDIS_ADDR="127.0.0.1:<REDIS_PORT>"
go test -tags integration -v -count=1 ./...
```

- `TEST_DATABASE_URL`: tests de repositorios (`users`, `likes`,
  `recommendations`), de la API HTTP de recomendaciones y del Processor.
  Los datos de prueba se borran por ID, pero los usuarios creados por
  algunos tests pueden quedar en la base.
- `TEST_REDIS_ADDR`: tests de la cola y del Processor con Redis. Usan
  claves con prefijo `test:` y UUID propio, y fallan en vez de limpiar
  claves ajenas; no ejecutan `FLUSHDB`.
- Los tests del Processor con Redis necesitan **ambas** variables.

## Detener los servicios

```bash
docker compose down
```

Esto detiene y elimina los contenedores conservando los volúmenes: los datos de
PostgreSQL (`postgres_data`) y las fotos de perfil (`avatars_data`).

> **⚠ Advertencia:** `docker compose down -v` elimina también los volúmenes, es
> decir, **borra de forma irreversible todos los datos de PostgreSQL y todas las
> fotos de perfil** (`avatars_data`). Úsalo solo para reiniciar el entorno desde
> cero.

Las decisiones de arquitectura y las reglas de trabajo están en [CLAUDE.md](CLAUDE.md).
