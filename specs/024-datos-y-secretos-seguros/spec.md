# Spec 024 — Datos y secretos seguros

- **Estado** · Propuesta, pendiente de aprobación humana (Art. I). El código de la fase 1 y de la fase 2 se escribió para revisión; **nada se aplica en Azure** sin la orden expresa de la persona responsable y su ventana. Producción solo se toca cuando esa persona lo indique.
- **Dueño propuesto** · BE-B (con `devops-mcp` para la aplicación en las VMs y `modelador-mongo` para los clientes de datos).
- **Dependencias** · 002 (configuración y clientes), 017 y 018 (despliegue por digest, dos VMs), `docs/migracion-cuenta-nueva.md` (topología de dos VMs). Cierra **H4** y la mitad de **H5** de `docs/calidad/evaluacion-qa-devsecops-2026-11-28.md`; implementa §3.5 y la fase B de `docs/seguridad/plan-nivel-bancario.md`.
- **Numeración** · La 022 sigue reservada para «Producción en alta disponibilidad» (plan bancario §9); la 023 es el correo transaccional.

## 1. Objetivo

Hoy el tráfico de la API de VM2 hacia MongoDB y Redis de VM1 viaja **sin cifrar** por la VNet (H4), y todos los secretos viven en archivos `/opt/vaiven/<entorno>/.env` de las VMs (H5). Esta spec cifra el tráfico a las bases con una CA propia, cierra Redis con usuarios por entorno (sin `default`) y mueve los secretos a **Azure Key Vault**, leídos con la identidad administrada de cada VM y entregados a la API en un archivo de memoria (tmpfs), no en disco.

Se entrega en dos fases, cada una con su PR y su ventana de aplicación:

- **Fase 1 · TLS interno (H4).**
- **Fase 2 · Key Vault (mitad de H5).** La otra mitad (JWT ES256 con `kid`) es la **fase 4**, fuera de esta spec (§5).
- **Fase 3 · Observabilidad de costo cero** (ampliación aprobada): Log Analytics dentro de la capa gratuita, Azure Monitor Agent, cuatro alertas básicas y Defender for Cloud en su plan gratuito (plan bancario, fase C parcial).

## 2. Historias

- **H-01 · P0** Como responsable de seguridad, quiero que MongoDB y Redis solo acepten conexiones cifradas con un certificado que la API verifica, para que nadie con acceso a la VNet lea contraseñas, sesiones ni datos personales.
- **H-02 · P0** Como responsable de seguridad, quiero que cada entorno tenga su propio usuario de Redis, limitado a sus claves y sin el usuario `default`, para que un entorno comprometido no toque al otro.
- **H-03 · P0** Como operador, quiero emitir, renovar y revisar los certificados con un script idempotente y una guía, sin que la clave de la CA salga de VM1.
- **H-04 · P1** Como responsable de seguridad, quiero que los secretos vivan en Key Vault y que cada VM los lea con su propia identidad, para no tener secretos en discos ni en el historial de comandos.
- **H-05 · P1** Como operador, quiero migrar de `.env` a Key Vault sin corte ni riesgo, con verificación previa y vuelta atrás inmediata.

## 3. Requisitos

### Fase 1 — TLS interno

| ID | Requisito |
| --- | --- |
| RF-01 | La API soporta conectarse a MongoDB con TLS verificando contra una CA privada indicada por `MONGO_TLS_CA_FILE` (o por `tls=true&tlsCAFile=` en la URI). La verificación del certificado y del nombre del servidor nunca se desactiva; TLS 1.2 como mínimo. |
| RF-02 | La API soporta conectarse a Redis por `rediss://` con una CA privada indicada por `REDIS_TLS_CA_FILE`, con el mismo criterio de verificación. |
| RF-03 | En `staging` y `production`, la configuración rechaza (sin imprimir la URI) un host de MongoDB o Redis que no sea `localhost`, `127.0.0.1`, `::1` ni el servicio interno de Compose (`mongo`, `redis`) si no usa TLS. Excepción temporal y explícita, anunciada en el arranque: `DATA_TLS_ALLOW_PLAINTEXT=true`, solo para la ventana de migración. |
| RF-04 | MongoDB arranca con `--tlsMode requireTLS` y Redis con `--port 0 --tls-port 6379`, también para la API de VM1 dentro de Compose. Las bases siguen sin puertos publicados salvo la IP privada de VM1 (`deploy/ha/data-publish-*.yml`). |
| RF-05 | Redis usa un archivo ACL con un usuario por entorno (`vaiven_staging`, `vaiven_production`), limitado a las claves `vaiven:<entorno>:*` y a los comandos que usa la API, y con el usuario `default` apagado. No queda `requirepass`. |
| RF-06 | Una CA privada se genera en VM1 con un script idempotente (`deploy/ha/tls-init.sh`). La clave de la CA nunca sale de VM1. Los certificados de servidor (uno por entorno y servicio) llevan como SAN `mongo`, `redis`, `localhost`, `127.0.0.1` y la IP privada de VM1. |
| RF-07 | `vm1-push.sh` envía a VM2 solo la CA **pública** y reescribe `MONGO_URI` y `REDIS_URL` con la IP privada de VM1; `vm2-receive.sh` acepta la orden `ca` y rechaza cualquier archivo con una clave. |
| RF-08 | `/healthz` y `/readyz` siguen funcionando en ambas VMs, y los healthchecks de Compose de MongoDB y Redis usan TLS. Los respaldos (`backup.sh`, `restore.sh`) y el aprovisionamiento usan TLS. |
| RF-09 | La renovación está documentada y comprobable: `tls-init.sh check` falla si algo vence en menos de 30 días; la renovación reemite los certificados de servidor sin cambiar la CA. |

### Fase 2 — Key Vault

| ID | Requisito |
| --- | --- |
| RF-10 | Bicep declara un Key Vault Standard con autorización RBAC, borrado suave y protección contra purga, con acceso de red restringido a la subred de las VMs y a la IP de administración. |
| RF-11 | Ambas VMs tienen identidad administrada asignada por el sistema, con el rol `Key Vault Secrets User` solo sobre ese vault. La parte de importación puede concederse de forma temporal y declarativa (`Key Vault Secrets Officer` para VM1) y retirarse al terminar. |
| RF-12 | `deploy/kv-fetch.sh` obtiene los secretos del entorno con la identidad administrada (IMDS → token → REST de Key Vault) y escribe el env de la API en `/run/vaiven/<entorno>.env` (tmpfs, 600), sin imprimir valores. Falla cerrado: sin Key Vault no se arranca una versión nueva con secretos desactualizados. |
| RF-13 | `remote-deploy.sh` usa Key Vault si `SECRETS_SOURCE=keyvault` y conserva el comportamiento actual con `.env` mientras no se migre. |
| RF-14 | `deploy/kv-import.sh` sube los `.env` actuales a Key Vault sin imprimir valores ni dejar rastro en el historial; `deploy/kv-verify.sh` compara por hash cada variable con su secreto y revisa permisos del archivo en tmpfs. |

### Fase 3 — Observabilidad de costo cero

| ID | Requisito |
| --- | --- |
| RF-15 | Un workspace de Log Analytics `PerGB2018` con retención de 30 días y **tope diario de ingesta de 0,15 GB** (< 5 GB al mes, la capa gratuita). |
| RF-16 | Azure Monitor Agent en las dos VMs, con su identidad administrada, y una regla de recolección con syslog (auth/authpriv en Info, daemon/kern/syslog en Warning) y los logs JSON de la API (facility `local1`), descartando en el agente los `request` que no son 5xx. |
| RF-17 | Los logs de la API salen en JSON también en `staging` y llegan al syslog por una capa opcional de Compose (`deploy/ha/logging-syslog.yml`) que `remote-deploy.sh` suma solo si está instalada; sin ella, todo sigue con `json-file`. |
| RF-18 | Cuatro alertas con un grupo de acción por correo: API caída (sondeo del balanceador), VM no disponible, ≥ 10 respuestas 5xx en 15 minutos, y ráfaga de `auth.login_failed` (≥ 30) o cualquier `auth.refresh_reuse` en 15 minutos. |
| RF-19 | Microsoft Defender for Cloud solo en plan **gratuito** (Foundational CSPM); los planes de pago quedan fijados en Free por un Bicep de ámbito de suscripción. |

| ID | Requisito no funcional |
| --- | --- |
| RNF-01 | Ningún secreto, clave ni contraseña en logs, en la línea de comandos (`ps`), en el repositorio ni en los mensajes de error. |
| RNF-02 | Sin dependencias nuevas en Go ni en el sistema de las VMs más allá de `openssl`, `curl` y `python3` (ya presentes en Ubuntu 24.04). |
| RNF-03 | Ventana de aplicación de la fase 1 en staging ≤ 15 minutos con la API sin servicio; la fase 2 sin corte. Ambas con reversión documentada y probada. |
| RNF-04 | Costo adicional estimado ≤ USD 1,5 al mes (plan §6) entre Key Vault y observabilidad; los certificados propios, Defender gratuito, el agente y el grupo de acción por correo cuestan USD 0. |
| RNF-05 | `go test -race` verde en `internal/platform/...` y `internal/config`; las integraciones con TLS reales corren en la CI. |

## 4. Criterios de aceptación

**Fase 1**
- **CA-01** Dado un MongoDB con `requireTLS`, la conexión de la API con la CA correcta funciona; en claro, con otra CA o con un nombre fuera del SAN, falla.
- **CA-02** Dado un Redis con `tls-port`, ACL y sin `default`, el límite de tasa, la caché y la revocación funcionan con el usuario del entorno; en claro, sin usuario, como `default` o con la CA equivocada no se entra, y el usuario no puede escribir fuera de `vaiven:<entorno>:*` ni ejecutar `FLUSHALL`.
- **CA-03** Dado `APP_ENV=staging` o `production`, un `MONGO_URI` o `REDIS_URL` con un host que no es local ni interno y sin TLS impide arrancar con un error que no repite la URI; con `DATA_TLS_ALLOW_PLAINTEXT=true` arranca y avisa.
- **CA-04** Dado el stack aplicado en staging, desde VM2 una conexión en claro a 10.20.1.10:27017 y :6379 es rechazada, la conexión TLS funciona, `/readyz` responde `ready` en las dos VMs y no hay errores de TLS en los registros de MongoDB y Redis.
- **CA-05** Dado `tls-init.sh init` ejecutado dos veces, la segunda no cambia la CA ni los certificados vigentes; `status` y `check` informan los vencimientos sin imprimir claves.

**Fase 2**
- **CA-06** Dado el Bicep, `bicep build`, el lint y `scripts/verify-ha-iac.mjs` pasan; el vault tiene RBAC, borrado suave, protección contra purga y acción de red por omisión `Deny`; solo las dos identidades de las VMs (y, de forma opcional, un administrador) tienen roles, ninguno más amplio que `Secrets User` salvo la ventana de importación.
- **CA-07** Dado `SECRETS_SOURCE=keyvault`, `remote-deploy.sh` genera el env en `/run/vaiven/<entorno>.env` con modo 600 y arranca la API sin leer `.env`; con `SECRETS_SOURCE=env` o sin definir, el comportamiento es el actual.
- **CA-08** Dado un Key Vault inalcanzable o un secreto ausente, el despliegue falla antes de tocar la API que está corriendo.
- **CA-09** Dado `kv-import.sh` y `kv-verify.sh`, todas las variables de ambos entornos coinciden por hash y ninguna salida contiene un valor.

**Fase 3**
- **CA-10** `bicep build`, lint y `scripts/verify-ha-iac.mjs` pasan; el verificador falla con una contraprueba si el tope diario sube de 0,15 GB, si se quita el tope, si una alerta de registros evalúa cada minuto o si el SKU deja de ser `PerGB2018`.
- **CA-11** `scripts/verify-security-free.mjs` falla si algún plan de Defender queda en `Standard` o tiene `subPlan`.
- **CA-12** Aplicada en staging: `Heartbeat`/`Syslog` reciben datos de las dos VMs en 10 minutos, una línea `security_event` de la API aparece en `Syslog` y una alerta de prueba llega al correo.

## 5. Fuera de alcance

- Certificado de cliente (mTLS) hacia las bases y una CA con rotación automática.
- **Fase 4 (otra spec o enmienda):** JWT con ES256 y `kid`, rotación sin corte y su guía; así se cierra la otra mitad de H5. Hasta entonces el JWT sigue HS256 con `JWT_ACCESS_SECRET`, ahora guardado en Key Vault.
- Que la API lea Key Vault directamente (sin pasar por Compose) o use archivos `_FILE`: las variables siguen entrando por el entorno del contenedor, así que **Docker conserva una copia en su configuración** (`docker inspect`). La fase 4 puede cerrar ese riesgo residual.
- Cifrado en reposo de MongoDB, cifrado por campo y respaldos WORM (fase C del plan bancario).
- Producción: el código y los archivos Compose de producción quedan listos, pero su aplicación es una orden aparte.

## 6. Decisiones pendientes

- [NEEDS CLARIFICATION: aprobar la spec (Art. I) y confirmar el dueño y la fecha de la ventana de staging de la fase 1.]
- [NEEDS CLARIFICATION: el Art. XIII.1 describe la cuenta gratuita; la cuenta nueva es de pago por uso (`docs/migracion-cuenta-nueva.md`). Confirmar que el costo de Key Vault (≈ USD 1/mes) cae bajo la enmienda de costos prevista en el plan bancario §8, o tramitar la enmienda (Art. XI).]
- [NEEDS CLARIFICATION: la protección contra purga es irreversible una vez activa. Confirmar los 90 días de retención del borrado suave.]
- [NEEDS CLARIFICATION: quién ejecuta `az login` para conceder temporalmente `Secrets Officer` a VM1 durante la importación (paso del runbook de la fase 2) y quién lo retira.]
