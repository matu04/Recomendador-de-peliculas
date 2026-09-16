# Prueba Técnica de Instant

Sistema de recomendación de películas que permitirá registrarse, explorar
películas, indicar likes y solicitar recomendaciones personalizadas procesadas
de forma asíncrona.

Monorepo con backend Go modular (API y worker) y frontend Flutter para
Web/iOS/Android. La arquitectura prevé PostgreSQL como fuente de verdad,
Redis como cola de trabajo, TMDB como catálogo y Groq para generar recomendaciones.

Este scaffold inicial contiene únicamente la estructura de directorios y los
archivos básicos de configuración y documentación. Las instrucciones completas
de ejecución se incorporarán a medida que avance la implementación.

Las decisiones de arquitectura y las reglas de trabajo están en [CLAUDE.md](CLAUDE.md).
