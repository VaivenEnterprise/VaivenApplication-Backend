# Plan 023 — Correo transaccional de cuenta

## 1. Arquitectura

Extender `internal/auth` con un servicio de correo de cuenta y puertos consumidos por `usecase`. SMTP vive en `internal/auth/adapter/smtp`. El módulo de autenticación ya se registra en `cmd/api/modules.go`. Conectar sus dependencias en `cmd/api/main.go`. Reutilizar normalización, validación de contraseñas, Argon2id, límites, errores y eventos del módulo.

## 2. Contrato propuesto

Todas las rutas usan el prefijo `/api/v1`, `Cache-Control: no-store` y errores del Art. IV. Publicar primero en `api/paths/auth.yaml` y `api/openapi.yaml`.

| Método y ruta | Protección | Cuerpo | Respuesta |
| --- | --- | --- | --- |
| POST /auth/email-verification/request | Sesión | — | 202 |
| POST /auth/email-verification/confirm | Sesión | `{code}` | 204 |
| POST /auth/password-reset/request | Pública | `{email}` | 202 |
| POST /auth/password-reset/confirm | Pública | `{email,code,newPassword}` | 204 |

La vista privada de cuenta agrega `emailVerifiedAt` opcional, con fecha UTC cuando exista. Las confirmaciones con código inválido, vencido, gastado o de otro propósito responden 400 `validation_failed` genérico. Las rutas limitadas devuelven 429 `rate_limited`. Las protegidas conservan 401 cuando falta sesión. La indisponibilidad global o función desactivada responde 503 `service_unavailable` sin tener en cuenta la existencia de la cuenta.

## 3. Persistencia y concurrencia

- Códigos decimales de ocho dígitos con vigencia de 15 minutos, cinco intentos por emisión y 60 segundos entre envíos. Se validan como cadena para admitir ceros iniciales. Redis limita por IP y por identidad seudonimizada con HMAC, incluidos correos desconocidos. Por identidad se permiten cinco solicitudes y diez confirmaciones por cada 15 minutos. Se aplica la degradación del Art. XIV.2 y MongoDB conserva el límite por código.
- `auth_email_challenges` conserva un desafío vigente por propósito y cuenta con identificador único, HMAC con clave de entorno y datos de vinculación, contador, vencimiento y estado. Comprobar vencimiento con el reloj aunque el índice TTL todavía no haya limpiado. Vincular la confirmación al correo corriente y a una cuenta activa elegible. Usar una escritura condicional o transacción para aplicar la mutación y consumir el desafío juntos. El esquema de `users` admite cuentas antiguas sin `emailVerifiedAt`.
- La solicitud pública encola de forma uniforme antes de consultar la cuenta, en la misma colección de desafíos. El trabajo y el desafío se identifican por HMAC de propósito e identidad. MongoDB otorga un arrendamiento de 30 segundos y limita cada emisión a tres intentos de entrega. El código se deriva mediante HMAC de un valor aleatorio único por emisión. La dirección de recuperación pendiente se cifra con AES-GCM y se elimina al terminar el envío. El trabajador descarta cuentas inelegibles. Un reintento tras respuesta SMTP ambigua puede duplicar el mensaje con el mismo código. La baja limpia de 021 purga trabajos y desafíos de la cuenta y su dirección anterior. Las operaciones concurrentes comprueban la generación vigente y el estado de cuenta.
- Confirmar recuperación revoca las familias de refresh en MongoDB en la misma transacción. Usar una generación de credenciales durable en el usuario, JWT y refresh. Comprobarla al emitir o validar sesiones, incluso con la bandera SMTP apagada después del uso, de modo que un login o refresh en curso que leyó el estado anterior no pueda crear una sesión vigente después del cambio. El rehash durante login compara el valor anterior al escribir para evitar sobreescribir una contraseña recién restablecida. La revocación rápida de 018 complementa el estado durable. Una falla en la revocación no puede dejar un código gastado y una credencial anterior activa. Tratar versiones ausentes como versión inicial y documentar el comportamiento de JWT emitidos antes del despliegue. No resetear factores de 019 ni sortear un MFA existente.

## 4. SMTP y operación

Usar biblioteca estándar (`net`, `net/smtp`, `crypto/tls`). Admitir 587 con STARTTLS obligatorio o 465 con TLS implícito según configuración. Verificar certificado y hostname y usar plazos para conexión y diálogo. Autenticar solo dentro del canal TLS. Validar encabezados y direcciones, enviar texto en es-MX y sanitizar errores operativos. Desactivar por defecto con `SMTP_ENABLED=false`. Al activar, validar `SMTP_HOST`, `SMTP_PORT`, `SMTP_TLS_MODE` (`starttls` o `implicit`), `SMTP_FROM`, `SMTP_USERNAME`, `SMTP_PASSWORD`, `EMAIL_CHALLENGE_SECRET` (mínimo 32) y `SMTP_TIMEOUT` (8 s por defecto, máximo 10 s); valores reales solo en variables del entorno. No añadir dependencias Go.

Antes de desplegar con el envío habilitado, `devops-mcp` verifica desde staging el acceso al puerto autorizado (preferir relay autenticado en 587), credenciales y remitente, así como la recepción en buzones de prueba aprobados. El proveedor, control de DNS del remitente, costo y tratamiento de destinatarios requieren decisión operativa. Registrar la operación en `docs/servicios.md` y la evidencia en `memoria.md`.

## 5. Pruebas y riesgos

Ejercitar generación, expiración, consumo único, fallos transaccionales, carreras con login/refresh/baja, documentos legados, tasa, respuestas uniformes y ausencia de secretos. Ejecutar integración con MongoDB, Redis y doble SMTP local con TLS. Probar servicio desactivado y regresión del contrato previo. La prueba de entrega real queda pendiente de configuración autorizada.

| Artículo | Verificación |
| --- | --- |
| I, X, XII | Revisión humana, contrato antes de código, dueño de auth y coordinación con móvil. |
| II, III, VIII | MongoDB es fuente de verdad, puertos hacia adentro, biblioteca estándar. |
| IV, V, VI, IX | OpenAPI, UTC, mensajes es-MX, TLS obligatorio y eventos sin datos personales ni códigos. |
| VII | Pruebas de lógica, integración y regresión. |
| XI, XIII, XV | Proveedor y operación externa sujetos a decisión, despliegue de staging tras CI y PR según rama del proyecto. |
| XIV | Redis para frecuencia y MongoDB para desafíos, intentos por desafío, trabajo de correo y estado de sesiones. |
