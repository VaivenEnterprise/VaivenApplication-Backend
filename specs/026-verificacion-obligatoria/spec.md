# Spec 026 — Verificación de correo obligatoria con enlace (backend)

- **Dueño sugerido:** BE-A (auth, specs 003 y 023). El reparto lo confirma el responsable en `ROADMAP.md`.
- **Depende de:** 003, 019 (MFA), 023 (correo transaccional) — desplegadas.
- **Modifica:** la regla de la spec 023 «la verificación es informativa» (RF-02 y CA-02 de la 023) y POL-12 en lo que toca al acceso.
- **Prioridad:** P1 · **Constitución:** v2.0.0 · **Estado:** **Aprobada** por la persona responsable el 2026-12-02 («no debe dejar acceder a quien no verifique su correo; ya verificado ya puede acceder») · **Fecha:** 2026-12-02
- **Alcance:** solo backend. Las pantallas del móvil las hace la persona dueña del repositorio móvil.

## 1. Objetivo y por qué

Hoy cualquiera puede registrarse con un correo que no es suyo y usar la app, porque la verificación de la spec 023 es solo informativa y no se pide nunca (la app no tiene la pantalla). La persona responsable pidió (2026-12-02):

1. **Nadie entra sin verificar su correo.** Al registrarse llega un correo con un botón **«Verificar»**.
2. **Al dar clic**, el correo queda verificado y la persona **regresa a la app**, al inicio de sesión.
3. **Las cuentas existentes** también deben verificar: al iniciar sesión se les manda el correo y no entran hasta verificar.
4. **La recuperación de contraseña no cambia** (correo → código → contraseña nueva).

## 2. Estado actual (verificado en el código, `develop` = `26fc134`)

| Tema | Hoy | Dónde |
|---|---|---|
| Registro | Crea la cuenta y devuelve `user` + `tokens` (sesión abierta). No manda correo | `internal/auth/usecase/register.go` |
| Login | Solo contraseña (y MFA si lo tiene). No mira `emailVerifiedAt` | `login.go`, `mfa.go` |
| Verificación | `POST /auth/email-verification/request` (con sesión) encola un **código** de 8 dígitos; `…/confirm` lo valida. Vence en 15 min, 5 intentos, reenvío cada 1 min | `internal/auth/usecase/email.go` |
| Correo | Texto plano: «Tu código para … es NNNNNNNN» | `internal/auth/adapter/smtp/sender.go` |
| Envío | Brevo por SMTP; funciona en staging (probado el 2026-12-02 con una recuperación real) | `.env` / Key Vault |
| App móvil | Esquema `vaiven://`; la pantalla de login es `vaiven://login` (`src/app/(auth)/login.tsx`). No tiene pantallas de correo | repo móvil |

## 3. Historias

| # | Prio. | Historia |
|---|---|---|
| H-01 | P1 | Como plataforma, quiero que solo entren personas que controlan su correo, para evitar cuentas falsas o con correos ajenos. |
| H-02 | P1 | Como persona nueva, quiero verificar con un solo clic en el correo y volver a la app para iniciar sesión. |
| H-03 | P1 | Como persona con cuenta anterior sin verificar, quiero que al intentar entrar me llegue el correo para verificar y seguir usando mi cuenta. |
| H-04 | P2 | Como persona que no recibió el correo, quiero pedir que me lo reenvíen sin tener sesión. |

## 4. Requisitos funcionales

- **RF-01 Interruptor.** La obligación se controla con `EMAIL_VERIFICATION_REQUIRED`; **por defecto vale lo mismo que `SMTP_ENABLED`** (C-3): donde hay correo, la obligación queda activa al desplegar. Exige `SMTP_ENABLED=true`: sin correo nadie podría verificar, así que la API no arranca con la obligación activa y el correo apagado. Se puede apagar con `EMAIL_VERIFICATION_REQUIRED=false` si hiciera falta.
- **RF-02 Registro.** Con la obligación activa, `POST /auth/register` crea la cuenta, encola el correo de verificación y responde **201** con `user` y `verificationRequired: true`, **sin `tokens`** (no abre sesión). Con la obligación apagada responde igual que hoy.
- **RF-03 Login bloqueado.** Con la obligación activa, si la contraseña es correcta y la cuenta (rol `user`) no tiene `emailVerifiedAt`, `POST /auth/login` responde **403 `forbidden`** con el mensaje «Verifica tu correo para entrar. Te enviamos un enlace a {correo enmascarado}.» y el detalle `{ "field": "email", "issue": "email_not_verified" }`, y encola un correo de verificación (respetando el reenvío de 1 min). Una contraseña incorrecta sigue dando 401 como siempre (no se revela si la cuenta está verificada).
- **RF-04 Sesiones abiertas.** Con la obligación activa, `POST /auth/refresh` de una cuenta sin verificar responde **403** con el mismo detalle, y `POST /auth/login/mfa` igual. Así las sesiones de antes dejan de renovarse y la persona pasa por el login (que le manda el correo).
- **RF-05 Correo con enlace.** El correo de verificación lleva un botón/enlace **«Verificar mi correo»** a `GET {EMAIL_LINK_BASE_URL}/api/v1/auth/email-verification/link?t=<token>`, y además el código de 8 dígitos (para quien prefiera escribirlo). Formato multiparte: texto plano + HTML sencillo.
- **RF-06 Token del enlace.** El token identifica el desafío (clave y nonce) y lleva una firma HMAC con `EMAIL_CHALLENGE_SECRET`; no es adivinable ni reutilizable. Vence con el desafío (15 min). Cada correo nuevo invalida el anterior.
- **RF-07 Clic en el enlace.** `GET …/email-verification/link` verifica el correo (misma transacción y reglas que `…/confirm`) y responde una **página HTML** corta: «¡Listo! Tu correo está verificado.» con el botón **«Abrir VAIVÉN»** a `{EMAIL_VERIFIED_APP_URL}` (por defecto `vaiven://login?verified=1`), al que además redirige solo. Si el enlace venció o ya se usó: página «Este enlace ya no sirve» con el botón para abrir la app (desde el login se puede pedir otro). Nunca muestra el correo ni datos de la cuenta.
- **RF-08 Reenviar sin sesión.** `POST /auth/email-verification/resend` con `{ "email": "…" }` encola el correo si la cuenta existe y no está verificada. Responde **202 siempre**, igual para cualquier correo (no revela si existe), con los mismos límites por IP y por correo que la recuperación.
- **RF-09 Todas las cuentas.** La obligación aplica a todas las cuentas, `admin` incluidas (C-1).
- **RF-10 Cuentas existentes (cambio del 2026-12-02).** Las cuentas activas creadas **antes del corte** `EMAIL_VERIFY_EXISTING_BEFORE` (por defecto `2026-12-02T12:00:00Z`) quedan **verificadas**: al arrancar, la API les pone `emailVerifiedAt` una sola vez (idempotente; solo con la obligación activa). Las creadas después del corte deben verificar. Decisión de la persona responsable: «pon ya verificados los correos que ya existan».
- **RF-11 Recuperación de contraseña.** El flujo no cambia. Al restablecer la contraseña con el código, el correo queda verificado (C-2): recibir el código prueba que la persona controla el correo.

## 5. Requisitos no funcionales

- **RNF-01 Sin enumeración:** `resend` y `password-reset/request` responden igual para cualquier correo; el 403 de RF-03 solo sale con la contraseña correcta.
- **RNF-02 Privacidad:** el correo del mensaje 403 va enmascarado (`a***@gmail.com`); los logs no llevan correos, tokens ni códigos.
- **RNF-03 Seguridad del enlace:** comparación en tiempo constante; la página HTML lleva `Cache-Control: no-store`, `Referrer-Policy: no-referrer` y CSP estricta (sin scripts externos); el token nunca se registra.
- **RNF-04 Contrato (Art. IV.6):** todo cambio se publica antes en `api/openapi.yaml`. `AuthResult.tokens` pasa a opcional y se agrega `verificationRequired`; es incompatible solo con la obligación activa, por eso existe RF-01.
- **RNF-05 Sin dependencias nuevas** (Art. VIII): `html/template`, `mime/multipart` y `crypto/hmac` de la biblioteca estándar.

## 6. Criterios de aceptación

| # | Criterio |
|---|---|
| CA-01 | Con la obligación activa, registrarse devuelve 201 sin tokens y llega un correo con el botón «Verificar». |
| CA-02 | Iniciar sesión sin verificar (contraseña correcta) da 403 `email_not_verified` y llega el correo; con contraseña incorrecta da 401. |
| CA-03 | Al abrir el enlace, el correo queda verificado, se ve la página de éxito y el botón abre `vaiven://login?verified=1`. Después el login da 200 con tokens. |
| CA-04 | Un enlace alterado, vencido, ya usado o de un correo anterior muestra «Este enlace ya no sirve» y no verifica nada. |
| CA-05 | `refresh` y `login/mfa` de una cuenta sin verificar dan 403 con la obligación activa. |
| CA-06 | `resend` da 202 para un correo inexistente, uno verificado y uno sin verificar; solo el último recibe correo. |
| CA-07 | Con la obligación apagada todo funciona como hoy y las pruebas existentes pasan. |
| CA-08 | La API no arranca con `EMAIL_VERIFICATION_REQUIRED=true` y `SMTP_ENABLED=false`. |
| CA-09 | Restablecer la contraseña con el código deja el correo verificado. |
| CA-10 | Al arrancar con la obligación activa, las cuentas activas anteriores al corte quedan verificadas; las posteriores y las dadas de baja no; un segundo arranque no cambia nada. |

## 7. Decisiones (2026-12-02)

- **C-1:** aplica a todas las cuentas, admins incluidos.
- **C-2:** restablecer la contraseña verifica el correo.
- **Existentes:** se dan por verificadas las anteriores al corte (reemplaza «verificar al entrar», 2026-12-02).
- **C-3:** activa por defecto donde `SMTP_ENABLED=true` (staging y producción). Efecto conocido: hasta que la app tenga la pantalla «Revisa tu correo», tras registrarse la app no recibe sesión y al iniciar sesión verá el mensaje del 403; el enlace del correo sí funciona y lleva de vuelta al login.
- El enlace usa `EMAIL_LINK_BASE_URL` (la URL pública de la API de cada entorno), definida en `deploy/docker-compose.yml` con el puerto del entorno.

## 8. Fuera de alcance

- Pantallas de la app móvil (las hace el dueño del repo móvil; se documenta en el contrato lo que debe manejar).
- Cambiar el flujo de recuperación de contraseña.
- Cambiar el correo de una cuenta.
