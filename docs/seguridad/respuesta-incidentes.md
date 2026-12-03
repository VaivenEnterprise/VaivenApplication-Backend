# Alertas de seguridad y respuesta a incidentes (spec 018, C-10)

- **Fecha:** 2026-11-18 · **Evaluador:** `scripts/security-alerts.mjs` · **Pruebas de activación:** `tests/security-controls.test.mjs` (en la CI, job Secrets)
- **Destinatarios:** **PENDIENTE DE OPERACIÓN.** La entrega ya está implementada: issue `security-alert` asignado a los usuarios de GitHub de la variable de repositorio `ALERT_ASSIGNEES` (titular y suplente), más un webhook opcional (`ALERT_WEBHOOK_URL`). Sin destinatarios, la entrega falla con «C-10 no operativo». **C-10 no cuenta como cumplido** hasta fijar los destinatarios que aceptaron el rol y comprobar la recepción con `Security alerts → synthetic`.
- **Tiempos objetivo:** detección ≤ 30 min (A1 a A4, escaneo programado) e inmediata (A5 y A6, en el despliegue); primera respuesta ≤ 15 min tras el aviso.
- **Sin servicios de pago:** no se usa Azure Monitor ni otro servicio con costo (Art. XIII.1).

## Las seis alertas

| ID | Qué detecta | Fuente | Umbral | Severidad | Estado de la fuente |
|---|---|---|---|---|---|
| A1 | Reutilización de un refresh token | Evento `auth.refresh_reuse` | **La primera** confirmada ya alerta; 3 o más en la ventana escalan a crítica | Alta → crítica | **Disponible** desde el 2026-11-18: `internal/auth` emite el evento (visto bueno de BE-A) y la reutilización revoca la familia y el acceso de esa sesión |
| A2 | Fallos o bloqueos de autenticación | Eventos `auth.login_failed` y `mfa.failed` (o `POST /api/v1/auth/login` con 401), y `ratelimit.blocked` de categoría `auth*` (límites por IP, cuenta e identidad) | 10 fallos **o** 5 bloqueos en la ventana (15 min); antes 20 fallos, que el límite de tasa nunca dejaba alcanzar (spec 027) | Media | **Disponible** en los registros actuales y en la regla `vaiven-alert-auth` de Azure |
| A3 | Aumento de 5xx | Registros de petición (`status`) | ≥ 5 % con al menos 50 peticiones en la ventana | Alta | **Disponible** |
| A4 | Reinicios anómalos del contenedor | `docker inspect -f '{{.RestartCount}}'` de la API en la VM | 2 o más desde la revisión anterior | Alta | **Disponible** (lectura en la VM con `cloudshell-run.sh`) |
| A5 | Vulnerabilidad crítica | Trivy en la CI y en el despliegue (por digest) | Cualquier crítica o alta con corrección | Crítica | **Disponible**: el workflow falla y no se despliega |
| A6 | Falla de la verificación de firma | Job de despliegue (`cosign verify`) | Cualquier falla | Crítica | **Disponible**: el workflow emite `supply_chain.signature_failed` y no se despliega |

## Cómo se revisan

En Azure Cloud Shell, sobre los registros recientes de la API (no imprime líneas, solo conteos):

```bash
docker logs --since 15m vaiven-staging-api-1 2>&1 > /tmp/api.log   # dentro de la VM, por cloudshell-run.sh
node scripts/security-alerts.mjs /tmp/api.log --restarts "$(docker inspect -f '{{.RestartCount}}' vaiven-staging-api-1)"
```

El código de salida es 2 si se dispara alguna alerta.

## Respuesta

| Alerta | Primeros pasos (≤ 15 min) | Después |
|---|---|---|
| A1 Reutilización de refresh | Confirmar que la familia quedó revocada. Si hay varias o se escaló, revocar todas las sesiones del usuario afectado (baja de sesiones por usuario) | Avisar al usuario; revisar si el token salió de un dispositivo comprometido |
| A2 Fallos de login | Verificar que el límite por cuenta y por IP está activo (429). Identificar si es contra una cuenta o contra muchas | Si persiste, bajar `LOGIN_ATTEMPTS_PER_ACCOUNT`; nunca registrar contraseñas ni correos completos |
| A3 5xx | `/readyz` (MongoDB y Redis). Revisar registros por `requestId` | Si empezó con un despliegue: reversión (`deploy-staging.yml` → rollback) |
| A4 Reinicios | Memoria y disco de la VM; registros previos al reinicio | Ajustar límites o revertir la versión |
| A5 Vulnerabilidad crítica | No se despliega (lo bloquea la CI). Actualizar la imagen base o la dependencia | Una excepción solo con CVE concreto, dueño y vencimiento (`.trivyignore.yaml`) |
| A6 Firma fallida | No se despliega. Comprobar que la imagen viene de este workflow y de `develop` | Si alguien publicó una imagen ajena en GHCR: rotar tokens del repositorio y revisar el registro |

## Pruebas de activación

`node --test tests/security-controls.test.mjs` comprueba que:
- cada alerta se dispara con su condición;
- no se dispara con tráfico normal;
- se respeta el umbral (uno menos no alerta).

Corre en cada PR.

# Bitácora de auditoría inmutable (spec 020, Fase 2)

- **Qué es:** colección `audit_log` de solo anexar con cadena de hash SHA-256. Complementa (no reemplaza) los eventos `security_event` de los registros: el log rota y vive en la VM; la bitácora prueba **quién hizo qué** y se verifica.
- **Qué se audita (catálogo cerrado):** `sanction.apply`, `incident.close`, `admin.incident.note.add`, `admin.report.resolve`, `admin.personal_data.read` (un administrador abre el detalle de una incidencia de terceras personas), `payment.report`, `payment.confirm`, `account.delete`, `auth.admin_login` y `auth.refresh_reuse`. Cada registro guarda solo actor y objetivo (ids de 24 hexadecimales), acción, hora UTC, `requestId` y resultado. Nunca correos, teléfonos, IP completas, notas, motivos ni montos.
- **Fallo cerrado:** la acción y su registro van en la misma transacción de MongoDB; si no se puede escribir el registro, la operación responde 503 sin efectos y se emite el evento `audit.write_failed` (severidad alta). Excepción deliberada: `auth.refresh_reuse` es de mejor esfuerzo (la respuesta ya es 401 y la revocación de la familia no debe esperar).
- **Límites conocidos:** no se registran los inicios de sesión fallidos de administradores (revelaría por tiempo de respuesta qué correos son admin; ya salen como `auth.login_failed`); las listas de administración no se auditan, solo el detalle de una incidencia; los cambios de correo, contraseña y MFA y `sanction.lift` están en el catálogo pero aún no se emiten (sin ruta o sin la spec 019).

## Verificar la cadena

```bash
go run ./cmd/admin audit-verify                 # 0 = íntegra, 1 = manipulación, 2 = error
go run ./cmd/admin audit-verify --export-head   # imprime "total hash" para anclar
go run ./cmd/admin audit-verify --head <hash>   # detecta el borrado de la cola
```

- **Ancla externa (RF-08):** después de cada revisión, guardar la salida de `--export-head` **fuera de la base** (comentario del issue de la revisión o archivo versionado; no contiene datos). Sin ancla, quien borre las últimas entradas no se detecta; con ancla, `--head` falla si el hash anclado ya no está en la cadena.
- **Periodicidad:** al terminar cada revisión de seguridad y antes de cada simulacro trimestral (C-10), contra staging, en solo lectura. La CI (`go test -tags=integration`) ejecuta `TestIntegrationAuditVerifyCommand`, `TestIntegrationVerifyDetectsTampering` y las demás pruebas de manipulación contra una base real: si la detección falla, la CI se pone en rojo.
- **Si sale 1:** no ejecutar escrituras sobre `audit_log`. Anotar la `seq` y el identificador que imprimió, conservar un volcado de solo lectura de la colección y de los registros de MongoDB, avisar al responsable de seguridad y tratarlo como un incidente de integridad (rotar credenciales de MongoDB y revisar quién tuvo acceso con permisos de `update` o `remove`).

## Retención (RF-07)

12 meses como mínimo, igual que la baja de cuenta (spec 021, D-4), sin purga automática y sin TTL. Pasado ese plazo, una purga manual conserva la cabeza anclada: se exporta el hash de cabeza y el total, y se documenta la nueva génesis antes de borrar. La baja de cuenta no rompe la cadena: la bitácora solo guarda el id seudónimo.

