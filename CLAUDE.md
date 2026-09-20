# Movienight — Prueba Técnica Instant

## Objetivo

Sistema de recomendación de películas (Movienight) para la prueba técnica de
Instant. El flujo obligatorio y las funcionalidades descritas abajo están
implementados; el trabajo actual es mantenimiento y documentación.

Flujo obligatorio:

registro → login → TMDB → likes → solicitud de recomendación → Redis →
worker → Groq → PostgreSQL → consulta de estado → recomendación visible.

La solución final debe levantarse desde cero mediante:

docker compose up --build

Priorizar siempre el flujo obligatorio antes que extras o pulido visual.

## Arquitectura cerrada

La arquitectura v1 ya está definida. No modificarla por iniciativa propia.

- Monorepo.
- Frontend Flutter para Web/iOS/Android.
- Riverpod para estado.
- go_router para navegación.
- Backend Go como monolito modular.
- Organización feature-first.
- PostgreSQL como fuente de verdad.
- Redis como cola de trabajo.
- API HTTP y worker como dos entrypoints del mismo backend.
- TMDB como fuente de información cinematográfica.
- Groq para inferencia.
- Token Bucket para rate limiting de Groq.
- Polling desde Flutter para consultar recomendaciones.
- Argon2id para passwords.
- JWT con expiración.
- Docker Compose para ejecutar el sistema completo.

Flutter nunca accede directamente a TMDB ni Groq.

Si aparece un problema que justifique cambiar una decisión arquitectónica:
1. explicar el problema;
2. proponer el cambio y sus trade-offs;
3. esperar aprobación antes de implementarlo.

## Estructura base

RecomendadorDePeliculas/
├── backend/
│   ├── cmd/            (api, worker, fakeproviders)
│   ├── internal/       (un paquete por módulo)
│   └── migrations/
├── frontend/           (Flutter, features en lib/features)
├── docs/               (documentación de entrega y diagrama)
├── docker-compose.yml
├── docker-compose.fake.yml   (solo pruebas, proveedores falsos)
├── .env.example
├── .gitignore
├── README.md
└── CLAUDE.md

No crear subcapas, interfaces o abstracciones adicionales hasta que una
necesidad concreta las justifique.

## Backend

Los módulos (`backend/internal`) son:

- auth y users: registro, login, JWT y Argon2id;
- movies: catálogo TMDB (populares, búsqueda, géneros, ficha, póster);
- likes, watched (con puntuación 1–5) e interests ("Me interesa");
- profile: nombre visible, foto de perfil, preferencias y onboarding;
- recommendations: solicitudes, cola Redis, worker, Groq, traducciones y feedback.

`cmd/fakeproviders` imita Groq y TMDB y solo se usa en pruebas.

Responsabilidades conceptuales:

- handlers: HTTP;
- services: casos de uso;
- repositories: persistencia;
- providers: integraciones externas.

Aplicar POO y SOLID de forma idiomática para Go: structs, métodos,
composición e interfaces pequeñas cuando aporten valor.

Evitar interfaces ceremoniales y sobrearquitectura.

## Persistencia

PostgreSQL almacena:

- users y user_preferences;
- movie_likes, movie_watches y movie_interests;
- recommendation_requests, recommendations, recommendation_feedback y
  recommendation_translations.

Estados de recommendation_requests:

- PENDING
- PROCESSING
- RETRYING
- COMPLETED
- FAILED

Proteger también en PostgreSQL:

- username único;
- un like por usuario/película;
- máximo una recommendation por request.

Redis coordina trabajo pendiente. No es fuente de verdad.

Cuando un like o recomendación referencia una película, guardar snapshot
mínimo:

- tmdb_movie_id;
- title;
- poster_path.

No replicar el catálogo de TMDB.

## Recomendaciones

Flujo:

API → PostgreSQL → Redis → worker → rate limiter → Groq → PostgreSQL.

Crear una recomendación responde 202 Accepted con request_id.

Un solo worker (invariante del diseño: la recuperación al arrancar y el
reencolado dependen de ello). Las traducciones de explicaciones las procesa el
mismo worker y comparten el rate limiter.

Rate limiting mediante Token Bucket local (`GROQ_RATE_PER_MINUTE`, ráfaga 1);
reintentos máximos con `RECOMMENDATION_MAX_ATTEMPTS`.

Ante errores temporales usar reintentos limitados con exponential backoff.
Ante 429 respetar Retry-After.

No realizar llamadas reales a Groq/TMDB desde unit tests.

## Seguridad

- Argon2id para passwords.
- JWT con expiración.
- Secrets únicamente mediante variables de entorno.
- Mantener .env.example sin credenciales.
- Nunca exponer API keys en Flutter.

No implementar inicialmente OAuth, refresh tokens ni roles.

## Docker

Docker Compose levanta: frontend Web (nginx, que también reenvía `/api/` y
cachea pósters), API, worker, PostgreSQL, Redis y `migrate` (un solo uso).
`docker-compose.fake.yml` se superpone para pruebas sin claves reales.

Usar healthchecks cuando corresponda y migraciones automáticas.

Criterio final:

docker compose up --build

debe dejar el producto utilizable desde un entorno limpio.

## Forma de trabajo

Trabajar incrementalmente y limitarse al scope solicitado.

Para cada tarea:

planificar brevemente → implementar → formatear → compilar →
ejecutar tests relevantes → verificar funcionamiento → corregir.

Una tarea NO está terminada porque el código haya sido generado.

No afirmar que funciona sin haberlo verificado.

No:
- realizar refactors generales no solicitados;
- modificar archivos no relacionados sin necesidad;
- agregar dependencias sin justificación;
- implementar extras antes del flujo obligatorio;
- rediseñar la arquitectura;
- crear abstracciones anticipadamente.

Al terminar cada tarea informar brevemente:
- qué cambió;
- qué comandos/tests se ejecutaron;
- resultado de la verificación;
- problemas pendientes.

## Documentación y aprendizaje

Actualizar README.md de forma incremental cuando un cambio afecte cómo
comprender o ejecutar el proyecto (nuevas variables de entorno, nuevos
comandos, nuevos endpoints, cambios en cómo levantar el sistema, etc.).

No usar README.md como bitácora: no registrar ahí el historial de tareas
realizadas, decisiones puntuales ya resueltas ni progreso cronológico. Ese
contenido va en el informe de cierre de tarea, no en la documentación
permanente del proyecto.

Al finalizar cada tarea, además del resumen de cierre, explicar lo
implementado.

No explicar línea por línea lo obvio; priorizar profundidad en las
decisiones no evidentes. 

## Idioma

Todo contenido destinado principalmente a personas debe escribirse en español:

- documentación;
- README;
- CLAUDE.md;
- comentarios explicativos del código;
- interfaz inicial.

Los comentarios de código deben estar en español, pero solo cuando aporten
información no evidente. Priorizar clean code sobre comentarios redundantes.

Usar inglés para identificadores del codebase:

- variables;
- funciones;
- métodos;
- structs;
- interfaces;
- packages;
- archivos de código;
- tablas y columnas;
- contratos de API.

Mantener en inglés terminología técnica habitual cuando traducirla resulte
artificial: backend, frontend, handler, service, repository, worker, endpoint,
rate limiting, testing, mock, framework, etc.

Regla general:
Código e identificadores → inglés.
Contenido destinado a personas → español.
Terminología técnica → forma habitual.

## Principio final

La IA implementa bajo supervisión humana.

El desarrollador debe poder comprender y explicar todo código incorporado.

Ante duda, elegir la solución más simple compatible con esta arquitectura.