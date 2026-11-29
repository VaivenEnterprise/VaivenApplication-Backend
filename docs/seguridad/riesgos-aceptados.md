# Registro de riesgos aceptados

Registro formal de los riesgos que el equipo **acepta de forma consciente**, con dueño, justificación, controles compensatorios, revisión y condición de reapertura. Un riesgo aceptado no es un hallazgo cerrado: sigue abierto hasta que se cumpla su condición de reapertura o se corrija. Los cambios se hacen por PR y requieren la aprobación de la persona dueña (Art. XI). Fecha de aceptación de todos: **2026-11-29**.

Relacionado: `docs/seguridad/plan-nivel-bancario.md`, `docs/seguridad/remediacion-2026-11.md`, `docs/seguridad/pentest-interno.md`.

| ID | Riesgo | Dueño | Aceptado | Próxima revisión | Reapertura |
|---|---|---|---|---|---|
| RA-01 | Sin WAF en el borde | Persona dueña del proyecto | 2026-11-29 | 2027-02-28 | Dominio propio |
| RA-02 | VMs ARM sin Trusted Launch | Persona dueña del proyecto | 2026-11-29 | 2027-02-28 | Cuota x86 disponible |
| RA-03 | Un solo nodo de MongoDB | Persona dueña del proyecto | 2026-11-29 | 2027-02-28 | RPO/RTO incumplido o presupuesto |
| RA-04 | Pentest externo pendiente | Persona dueña del proyecto | 2026-11-29 | 2027-02-28 | Presupuesto o requisito externo |

La «persona dueña» es quien decide el gasto y la arquitectura (Art. XI); su nombre se anota en el PR de aprobación, no en este archivo.

## RA-01. Sin WAF en el borde

- **Decisión:** la persona dueña decidió no contratar un WAF: no hay presupuesto ni dominio propio.
- **Riesgo:** los ataques de capa 7 (inyección, bots, abuso volumétrico) llegan a la API sin filtrado previo.
- **Controles compensatorios:**
  - límite de tasa en Redis, compartido por todas las réplicas: **120/min por IP** en general y **10/min en rutas de autenticación** (prueba con `X-Forwarded-For` falso: 120 × 200 y 10 × 429, en `docs/seguridad/balanceo-y-compresion.md`);
  - límite de cuerpo de **1 MiB** (`internal/adapter/http/respond/body.go`);
  - NSG que solo admite los puertos necesarios (`docs/seguridad/balanceo-y-compresion.md`);
  - ZAP activo autenticado en `.github/workflows/zap-isolated.yml`, con puerta que falla ante cualquier High;
  - fuzzing (`.github/workflows/fuzz-nightly.yml`) y pruebas de autorización (IDOR 27/27, ver RA-04).
- **Evidencia:** `docs/seguridad/balanceo-y-compresion.md`; `docs/seguridad/matriz-018.md` (C-09, corrida local del 2026-11-18: 0 High y 0 Medium); `docs/seguridad/pentest-interno.md`.
- **Revisión:** 2027-02-28, o antes si hay un incidente de abuso.
- **Reapertura:** al tener **dominio propio**, poner **Cloudflare (plan gratuito)** delante, con **Authenticated Origin Pulls** y un NSG que solo admita los rangos de Cloudflare. También si el límite de tasa se supera de forma sostenida o si ZAP o el fuzzing encuentran una clase de ataque que un WAF habría detenido.

## RA-02. VMs ARM sin Trusted Launch

- **Decisión:** la suscripción nueva bloquea las VMs B x86 en todas las regiones, así que se usa ARM (Ampere Altra, `B*ps_v2`), que **no admite Trusted Launch** (tipo de seguridad `Standard`).
- **Riesgo:** sin arranque seguro ni vTPM, un compromiso a nivel de arranque o firmware sería más difícil de detectar.
- **Controles compensatorios:**
  - imagen oficial **Ubuntu 24.04 `server-arm64`**, solo llave SSH (sin contraseña);
  - NSG restrictivo y **VMs sin IP pública**;
  - despliegue por digest con firma verificada (C-06 y C-07 en `docs/seguridad/matriz-018.md`);
  - respaldos cifrados fuera de la VM (ver RA-03).
- **Evidencia:** `docs/migracion-cuenta-nueva.md` (red y precios), `infra/modules/pilot-vm.bicep`, `docs/seguridad/balanceo-y-compresion.md`.
- **Revisión:** 2027-02-28.
- **Reapertura:** si la suscripción permite VMs x86 con Trusted Launch (o Azure lo habilita en ARM), migrar; o si una revisión de seguridad lo exige.

## RA-03. Un solo nodo de MongoDB

- **Decisión:** un único MongoDB por entorno (replica set de un nodo en Docker Compose); no hay presupuesto para tres nodos.
- **Riesgo:** perder el nodo o el disco significa indisponibilidad hasta restaurar, y posible pérdida de datos desde el último respaldo.
- **Controles compensatorios:**
  - respaldos **cifrados** con `sha256` y manifiesto de conteos (`scripts/backup.sh`: `.archive.gz.enc`, `.sha256`, `.counts.json`), con copia fuera de la VM en Cloudinary y los 8 más recientes en la VM;
  - **restauración probada**: `scripts/restore.sh` compara los conteos con el manifiesto y termina con `RESTORE_RESULT=ok` y `0 diferencias`; falla si el archivo fue alterado o la frase es incorrecta;
  - objetivos **RPO ≤ 1 h y RTO ≤ 4 h** (`docs/seguridad/plan-nivel-bancario.md`, «Respaldos inmutables»); procedimiento en `docs/respaldos.md`.
- **Pendiente:** el RPO/RTO está fijado como objetivo; falta anotar en `docs/respaldos.md` la frecuencia real del respaldo y un simulacro cronometrado. Hasta entonces, el RPO efectivo es el intervalo entre respaldos.
- **Evidencia:** `docs/respaldos.md`, `scripts/backup.sh`, `scripts/restore.sh`, `docs/migracion-cuenta-nueva.md` (restauración).
- **Revisión:** 2027-02-28, con un simulacro de restauración anotado.
- **Reapertura:** un simulacro que supere el RPO o el RTO, una pérdida de datos real, o presupuesto para un replica set de tres nodos o un servicio administrado.

## RA-04. Pentest externo pendiente

- **Decisión:** no se contrata un pentest externo por falta de presupuesto.
- **Riesgo:** la validación la hace solo el propio equipo con herramientas automáticas; puede haber fallos de lógica o cadenas de ataque que no detecten.
- **Controles compensatorios:**
  - **ZAP activo autenticado** (`.github/workflows/zap-isolated.yml`, semanal y en PR relevantes);
  - **fuzzing** (`.github/workflows/fuzz-nightly.yml`, `scripts/fuzz.sh`);
  - **IDOR de tercero 27/27**, 401 en 64/64 y 403 de admin 6/6 (`docs/calidad/evaluacion-qa-devsecops-2026-11-28.md`; pruebas `TestIntegration*IDOR`);
  - **pruebas de mutación** (`.github/workflows/mutation.yml`, `scripts/mutation.sh`, `docs/pruebas-ci.md`);
  - pentest interno documentado (`docs/seguridad/pentest-interno.md`) y respuesta a incidentes (`docs/seguridad/respuesta-incidentes.md`).
- **Pendiente:** `pentest-interno.md` anota que falta enlazar la primera ejecución en Actions de `fuzz-nightly.yml` y de `zap-isolated.yml` autenticado; este registro no la sustituye.
- **Evidencia:** los archivos citados y la última corrida de cada workflow en Actions.
- **Revisión:** 2027-02-28, y antes de cualquier lanzamiento público.
- **Reapertura:** presupuesto, requisito de un cliente o regulador, o un hallazgo crítico que muestre una brecha en las pruebas internas.
