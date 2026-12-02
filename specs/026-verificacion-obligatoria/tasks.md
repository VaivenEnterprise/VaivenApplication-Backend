# Tareas 026 — Verificación de correo obligatoria con enlace (backend)

- **Estado:** aprobada el 2026-12-02 · Rama `feat/SPEC-26-Fase-1` → PR a `develop`.

- [x] **T001** Contrato: `api/openapi.yaml`, `api/paths/auth.yaml` y bundle
- [x] **T002** Configuración `EMAIL_VERIFICATION_REQUIRED`, `EMAIL_LINK_BASE_URL`, `EMAIL_VERIFIED_APP_URL` y compose
- [x] **T003** Dominio: `EmailVerified`, `MaskEmail`, error 403
- [x] **T004** Correo: token de enlace, `VerifyLink`, `ResendVerification`, recuperación que verifica, mensaje con botón
- [x] **T005** Cuenta: registro sin tokens, login, login MFA y refresh bloqueados
- [x] **T006** HTTP: registro, página del enlace, reenvío y composición en `cmd/api`
- [x] **T007** Integración, verificación (`vet`, `golangci-lint`, `-race`) y PR
- [x] **T008** Cuentas existentes verificadas al arrancar (RF-10, CA-10): `UserRepo.VerifyExistingBefore`, `EMAIL_VERIFY_EXISTING_BEFORE` y llamada en `cmd/api`
