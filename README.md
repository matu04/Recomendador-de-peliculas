# Movienight

Sistema de recomendación de películas: el usuario configura sus preferencias, selecciona al menos 5 películas favoritas y pide una recomendación personalizada, que
un modelo de lenguaje genera de forma asíncrona a partir del catálogo de TMDB.

Monorepo con backend Go modular (API y worker) y frontend Flutter (compilado
y desplegado como Web). PostgreSQL es la fuente de verdad, Redis la cola de
trabajo, TMDB el catálogo y Groq genera las recomendaciones.

## Funcionalidades principales

- Registro e inicio de sesión.
- Catálogo y búsqueda de películas mediante TMDB, con ficha y tráiler.
- Favoritas, películas vistas (con puntuación de 1 a 5) y "Me interesa".
- Preferencias del usuario (géneros y descripción de gustos).
- Recomendaciones personalizadas mediante Groq, con ánimo, duración y nota
  opcionales.
- Historial y feedback ("me interesa" / "no me interesa") sobre cada
  recomendación.
- Perfil con nombre visible y foto (avatar).
- Explicación de la recomendación en español o inglés.

## Tecnologías

Flutter Web · Go · PostgreSQL · Redis · Groq · TMDB · Nginx · Docker Compose

La justificación de cada elección está en
[docs/DOCUMENTACION_TECNICA.md](docs/DOCUMENTACION_TECNICA.md#3-tecnologías-y-justificación).

## Arquitectura

![Arquitectura de Movienight](docs/architecture/architecture-diagram.svg)

El navegador (Flutter Web) habla solo con Nginx, que sirve la aplicación y
reenvía las llamadas a la API Go. La API lee y escribe en PostgreSQL, consulta
TMDB para el catálogo y encola las solicitudes de recomendación en Redis. El
worker (un proceso Go aparte) consume esa cola, pide una sugerencia a Groq, la
valida contra TMDB y guarda el resultado en PostgreSQL.

Detalle completo de componentes y conexiones en
[docs/DOCUMENTACION_TECNICA.md](docs/DOCUMENTACION_TECNICA.md#2-arquitectura).

## Ejecución local

Requiere Docker y Docker Compose.

```bash
cp .env.example .env
```

Completar en `.env`:

- `POSTGRES_PASSWORD`
- `JWT_SECRET`
- `TMDB_ACCESS_TOKEN`
- `GROQ_API_KEY`

```bash
docker compose up --build
```

La aplicación queda en <http://localhost:3000>.

Para probar el flujo completo sin claves reales y sin consumir cuota, existe
un modo con proveedores falsos de Groq y TMDB:

```bash
docker compose -f docker-compose.yml -f docker-compose.fake.yml up --build
```

## Tests

Backend:

```bash
cd backend
go test ./...
```

Frontend:

```bash
cd frontend
flutter test
```

## Documentación

- [docs/DOCUMENTACION_TECNICA.md](docs/DOCUMENTACION_TECNICA.md): documento
  principal de la entrega — arquitectura, justificación de tecnologías,
  endpoints, flujo de recomendaciones, rate limiting, ejecución y
  limitaciones.
- [docs/DEVELOPMENT_TOOLS.md](docs/DEVELOPMENT_TOOLS.md): herramientas
  utilizadas durante el desarrollo.
- [docs/entrega-md/README.md](docs/entrega-md/README.md): índice de los
  archivos Markdown de instrucciones utilizados durante el proceso.