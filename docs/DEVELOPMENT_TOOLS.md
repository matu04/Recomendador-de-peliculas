# Herramientas de desarrollo

Registro breve de las herramientas pertinentes a la prueba técnica. Las
dependencias de ejecución (PostgreSQL, Redis, Nginx, Groq, TMDB, librerías) se
explican en [DOCUMENTACION_TECNICA.md](DOCUMENTACION_TECNICA.md#3-tecnologías-y-justificación).

## IA y documentación

| Herramienta | Función | Papel en el proyecto |
|---|---|---|
| **Claude Code** | Asistente de programación con IA de Anthropic. | Utilizado durante el desarrollo. Las instrucciones del proyecto están en [entrega-md/proyecto/CLAUDE.md](entrega-md/proyecto/CLAUDE.md). |
| **Archify** ([repositorio](https://github.com/tt-a1i/archify), MIT) | Skill de Claude Code que genera diagramas de arquitectura como HTML con SVG. | Utilizada para generar el diagrama de arquitectura (ver abajo). Instrucciones en [entrega-md/skills/archify](entrega-md/skills/archify/SKILL.md). |
| **Context7 (`ctx7`) y skill `find-docs`** ([repositorio](https://github.com/upstash/context7), MIT) | CLI y skill para consultar documentación actualizada de librerías y APIs. | Utilizados para consultar documentación durante el desarrollo. Instrucciones en [entrega-md/context7](entrega-md/context7/SKILL.md). |
| **Plugin Dart and Flutter** (`dart-flutter`, v1.0.5, [repositorio](https://github.com/flutter/agent-plugins), BSD-3-Clause) | Plugin oficial de Claude Code que incorpora skills y el servidor MCP de Dart para el ecosistema Flutter/Dart (análisis, tests, hot reload, inspección de widgets). | **Instalado y habilitado** para disponer de herramientas especializadas de Flutter/Dart. |

### Diagrama de arquitectura

| Archivo | Rol |
|---|---|
| [architecture.spec.json](architecture/architecture.spec.json) | Especificación del diagrama (fuente). |
| [architecture-diagram.html](architecture/architecture-diagram.html) | Diagrama interactivo generado por Archify. |
| [export_static_svg.py](architecture/export_static_svg.py) | Script que extrae el SVG del HTML y lo deja autónomo. |
| [architecture-diagram.svg](architecture/architecture-diagram.svg) | SVG final incluido en la documentación técnica. |

## Desarrollo

| Herramienta | Función | Papel en el proyecto |
|---|---|---|
| **Git y GitHub** | Control de versiones y repositorio remoto. | Historial y alojamiento del código ([repositorio](https://github.com/matu04/Recomendador-de-peliculas)). |
| **Docker y Docker Compose** | Contenedores y orquestación local. | Construyen y ejecutan el sistema completo. |
| **Go** | Lenguaje compilado. | Backend (API y worker); `go build` y `go test`. |
| **Flutter y Dart** | Framework y lenguaje multiplataforma. | Frontend (SDK 3.47.5); `dart analyze` y `flutter test`. |
| **Python 3** | Lenguaje de scripting. | Ejecuta el script de exportación del SVG. |
| **Node.js** | Entorno de ejecución de JavaScript. | Ejecuta Archify y el CLI `ctx7` (mediante `npx`). |
