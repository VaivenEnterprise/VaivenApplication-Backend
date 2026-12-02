# Plan 026 — Verificación de correo obligatoria con enlace (backend)

- **Spec:** `spec.md` · **Estado:** aprobada el 2026-12-02 · **Constitución:** v2.0.0
- **Sin dependencias nuevas:** `html/template`, `mime/multipart`, `crypto/hmac`, `net/url` (biblioteca estándar).

## 1. Diseño por capa

| Capa | Cambio |
|---|---|
| `config/email.go` | `SMTP.VerificationRequired` (`EMAIL_VERIFICATION_REQUIRED`, por defecto = `SMTP_ENABLED`; exige SMTP), `SMTP.LinkBaseURL` (`EMAIL_LINK_BASE_URL`, https; obligatoria con la obligación activa) y `SMTP.VerifiedAppURL` (`EMAIL_VERIFIED_APP_URL`, por defecto `vaiven://login?verified=1`; esquemas `vaiven`, `exp`, `exps`, `https`) |
| `auth/domain` | `User.EmailVerified()`, `MaskEmail`, `EmailNotVerified(masked)` (403 con detalle `email`/`email_not_verified`), `IsEmailNotVerified` |
| `auth/usecase` (cuenta) | `Deps.VerificationRequired` y `Deps.Verifier` (puerto `RequestVerification(ctx, userID)`). Registro: sin tokens y encola el correo. Login, login MFA y refresh: 403 si no está verificada; el login encola el correo (enfriamiento de 1 min de la cola) |
| `auth/usecase` (correo) | Token de enlace `<userId>.<nonce>.<hmac>` (la clave de búsqueda la recalcula el servidor con HMAC; ningún dato de la URL llega tal cual a la consulta, CodeQL go/sql-injection); `VerifyLink(ctx, token)`; `ResendVerification(ctx, email)` (202 siempre); el correo lleva el enlace; restablecer la contraseña también verifica el correo |
| `auth/adapter/smtp` | Mensaje multiparte (texto + HTML) con botón «Verificar mi correo» y el código |
| `auth/adapter/http` | `register` responde `verificationRequired` sin tokens; `GET /auth/email-verification/link` (página HTML con `no-store`, `no-referrer` y CSP propia, botón y redirección a la app); `POST /auth/email-verification/resend` con los límites de la recuperación |
| `cmd/api` | El servicio de correo se crea antes que el de la cuenta y se le pasa como `Verifier` |
| `deploy/docker-compose.yml` | `EMAIL_LINK_BASE_URL: https://vaiven-api.westus2.cloudapp.azure.com:${API_PORT}` (sobrescribible) |
| Contrato | `AuthResult.tokens` opcional, `verificationRequired`, 403 en login, refresh y login MFA, rutas `link` y `resend` |

## 2. Pruebas

Unitarias de configuración, dominio, casos de uso (registro, login, MFA, refresh, enlace válido/alterado/vencido/usado, reenvío sin enumeración, recuperación que verifica), mensaje SMTP y handlers HTTP; integración con MongoDB del flujo completo (registro → correo → enlace → login) contra el contrato.

## 3. Riesgos

| Riesgo | Mitigación |
|---|---|
| La app actual no maneja el registro sin tokens | Documentado; el 403 trae un mensaje legible y el enlace lleva al login |
| Antivirus del correo que abren el enlace | Abrir el enlace solo prueba acceso al buzón, que es lo que se quiere verificar |
| Admins sin correo real | Pueden verificar por el enlace que se envía al iniciar sesión |
