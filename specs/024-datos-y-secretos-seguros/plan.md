# Plan 024 — Datos y secretos seguros

## 1. Arquitectura

```mermaid
flowchart LR
  subgraph VM1[vaiven1-vm · 10.20.1.10]
    CA[(tls-private/ca/ca.key<br/>root 0400, nunca sale)]
    API1[API stg + prod] -->|TLS, SAN mongo/redis| M[(MongoDB 7<br/>requireTLS)]
    API1 -->|rediss, ACL por entorno| R[(Redis 7<br/>port 0 + tls-port)]
  end
  subgraph VM2[vaiven2-vm · 10.20.1.11]
    API2[API stg + prod]
  end
  API2 -->|TLS, SAN IP privada| M
  API2 -->|rediss| R
  CA -.firma.-> M & R
  CA -.solo ca.crt, por vm1-push.sh ca.-> API2
  KV[(Key Vault<br/>RBAC, purge protection)] -.IMDS → token → REST.-> VM1 & VM2
```

### Fase 1 — TLS interno

- **Clientes (Go).** `internal/platform/mongodb.Connect(..., WithTLSCAFile(path))` y `internal/platform/redis.NewClient(url, env, WithTLSCAFile(path))`. Ambos cargan **solo** la CA indicada (no la del sistema), exigen TLS 1.2+ y verifican el nombre contra el host de la conexión. Sin la opción, el comportamiento anterior (URI/URL) no cambia. Sin dependencias nuevas.
- **Configuración.** `MONGO_TLS_CA_FILE`, `REDIS_TLS_CA_FILE` y la política de `internal/config/datatls.go`: en `staging`/`production` un host que no sea `localhost`, `127.0.0.1`, `::1`, `mongo` ni `redis` exige TLS. `DATA_TLS_ALLOW_PLAINTEXT=true` es la válvula temporal para la ventana (se anuncia en el arranque y `tls-init.sh env` la quita).
- **CA y certificados.** `deploy/ha/tls-init.sh` (VM1, root, idempotente): CA RSA 3072 (10 años; clave 0400 root, `tls-private/ca/ca.key`), y por entorno un certificado de MongoDB (`server.pem`) y otro de Redis (`server.crt`/`server.key`), RSA 2048 y 365 días, con SAN `mongo`, `redis`, `localhost`, `127.0.0.1` y la IP privada de VM1. Cada entorno tiene sus propias claves de servidor (Art. XIII.6). `ca-public/ca.crt` es lo único que llega a las APIs.
- **MongoDB.** `--tlsMode requireTLS --tlsCertificateKeyFile … --tlsCAFile … --tlsAllowConnectionsWithoutCertificates`. La CA hace falta porque el nodo se conecta a sí mismo por `mongo:27017` (replica set de un nodo, probado). Sin certificado de cliente: usuario y contraseña siguen siendo la autenticación (RF-04).
- **Redis.** `--port 0 --tls-port 6379 --aclfile users.acl`, sin `requirepass`. El ACL lo genera `tls-init.sh acl <env>` a partir de `REDIS_PASSWORD` (solo guarda el SHA-256): `user default off` y `user vaiven_<env> on #<sha> ~vaiven:<env>:* resetchannels -@all +@read +@write +@keyspace +@scripting +@connection +ping -@dangerous`. La misma línea se prueba contra un Redis real en `internal/platform/redis/tls_integration_test.go` (límite, caché, scripts Lua y revocación). Redis ya no corre como root dentro del contenedor.
- **API.** El `.env` pasa a `REDIS_URL=rediss://vaiven_<env>:…@redis:6379/0` (VM1) o `@10.20.1.10:<puerto>` (VM2, lo reescribe `vm1-push.sh env`), más `MONGO_TLS_CA_FILE=/tls/ca.crt` y `REDIS_TLS_CA_FILE=/tls/ca.crt`. `deploy/docker-compose.yml` monta `/opt/vaiven/ca-public` en `/tls` (solo lectura). `remote-deploy.sh` se niega a arrancar si el `.env` pide la CA y el archivo no existe.
- **Puertos y red.** Sin cambios: los mismos puertos (27017/6379 staging, 27117/6479 producción) y el NSG `data-from-vm2`. Solo cambia lo que viaja por ellos.
- **Healthchecks y herramientas.** `mongosh --tls --tlsCAFile` y `redis-cli --tls --cacert --user` en Compose; `backup.sh`, `restore.sh` y los scripts de aprovisionamiento agregan TLS cuando el contenedor monta la CA.
- **Renovación.** Certificados de servidor de 365 días; `tls-init.sh check` (sale 1 si vence algo en < 30 días) para el cron o `alert-scan`; `renew` reemite sin tocar la CA y se cargan con un reinicio breve de `mongo` y `redis` (runbook). La CA vence en 10 años: su rotación (reemitir todo y repartir la nueva `ca.crt`) está documentada pero no automatizada.

### Fase 2 — Key Vault

- **Bicep.** `infra/modules/ha-keyvault.bicep`: Key Vault `standard`, `enableRbacAuthorization`, `enableSoftDelete` (90 días), `enablePurgeProtection`, `publicNetworkAccess: Enabled` con `networkAcls.defaultAction: Deny`, `bypass: None`, `virtualNetworkRules` con la subred de las VMs y `ipRules` con la IP de administración. La subred gana el *service endpoint* `Microsoft.KeyVault` (`ha-network.bicep`). `pilot-vm.bicep` acepta `systemAssignedIdentity` (apagado por omisión: el piloto no cambia) y devuelve el `principalId`; `ha.bicep` lo enciende en las dos VMs.
- **Roles.** Para cada identidad, `Key Vault Secrets User` (`4633458b-17de-408a-b874-0445c86b69e6`) con alcance **el vault**, nada más. Opcional: `Key Vault Secrets Officer` al `keyVaultAdminObjectId` y, solo con `keyVaultImportWindow=true`, a VM1 para que `kv-import.sh` suba los secretos sin que salgan de VM1; se vuelve a desplegar con `false` y el rol desaparece.
- **Nombres de secretos.** `<entorno>-<VARIABLE con "_" → "-">` (p. ej. `staging-JWT-ACCESS-SECRET`): Key Vault solo admite letras, dígitos y guiones, y los nombres de variable no llevan guiones, así que la conversión es reversible.
- **Scripts (`deploy/`).** `kv-lib.sh` (token por IMDS, lista, lectura y escritura por REST; el token y los valores nunca van en `argv`: cabecera con `curl -H @archivo` en tmpfs y cuerpos por `stdin`), `kv-fetch.sh <entorno>` (genera `/run/vaiven/<entorno>.env`, 600, atómico, falla si falta una variable obligatoria o un valor tiene saltos de línea), `kv-import.sh <entorno>` (sube el `.env` actual, sin imprimir) y `kv-verify.sh <entorno>` (compara SHA-256 variable por variable y revisa permisos).
- **Despliegue.** `remote-deploy.sh` con `SECRETS_SOURCE=keyvault` ejecuta `kv-fetch.sh`, usa `docker compose --env-file /run/vaiven/<entorno>.env` y exporta `VAIVEN_ENV_FILE` (en `deploy/docker-compose.yml`, `env_file: ${VAIVEN_ENV_FILE:-.env}`). Con `env` (por omisión) nada cambia. El workflow `deploy-staging.yml` envía los scripts (`KV_B64`) y lee `vars.SECRETS_SOURCE` (por omisión `env`). Un fallo de Key Vault detiene el despliegue **antes** de tocar la API en marcha.
- **Riesgo residual (se cierra en la fase 4).** El env sigue entrando al contenedor como variables de entorno: Docker conserva una copia en la configuración del contenedor (`docker inspect`, `/var/lib/docker/containers/…`). Lo que se elimina es el `.env` en el directorio del proyecto, en el historial y en las copias de trabajo. La fase 4 evalúa que la API lea Key Vault o archivos de secretos directamente.
- **Fase 4 (fuera de esta spec).** JWT ES256 con `kid`: la clave privada en Key Vault, `kid` en los tokens, y rotación sin corte aceptando la clave anterior mientras viva el último token. Toca `internal/platform/security` y `internal/auth` (BE-A).

### Fase 3 — Observabilidad de costo cero

- **Bicep.** `infra/modules/ha-observability.bicep` (módulo 8 de `ha.bicep`): workspace `PerGB2018`, 30 días, `workspaceCapping.dailyQuotaGb: 0.15`; regla de recolección Linux (syslog); extensión `AzureMonitorLinuxAgent` y asociación a cada VM; grupo de acción por correo (`VAIVEN_ALERT_EMAIL`, nunca en el repositorio); 2 alertas de métrica (sondeo del balanceador `DipAvailability` por VM y puerto; `VmAvailabilityMetric`) y 2 alertas de registros cada 15 minutos (5xx; ráfaga de `auth.login_failed`/`refresh_reuse`). `infra/security-free.bicep` (ámbito de suscripción): `Microsoft.Security/pricings` en `Free` (incluye `CloudPosture`, Foundational CSPM), en serie.
- **Logs de la API.** El logger escribe JSON también en `staging` (antes solo `production`). `deploy/ha/logging-syslog.yml` cambia el driver a `syslog` (facility `local1`, etiqueta `vaiven-api`, no bloqueante); es opt-in: `remote-deploy.sh` lo suma si existe `/opt/vaiven/<entorno>/docker-compose.logging.yml`. Lo que no entra: logs de MongoDB y Redis (volumen) y los `request` que no son 5xx (se descartan en el agente: la cuota vale más que el detalle).
- **Cuota.** 0,15 GB/día × 31 < 5 GB: aunque algo genere ruido, la ingesta se detiene al tope (la alerta de «sin datos» no se incluye: sería una regla de pago). Las líneas de seguridad y los 5xx son lo último que debería quedarse sin cuota, por eso el filtro está en el origen.
- **Riesgos.** (1) Soporte del agente en Ubuntu 24.04 arm64: documentado como compatible; si la extensión falla, las VMs no se ven afectadas (la alerta de métrica no depende del agente). (2) `VmAvailabilityMetric` y `DipAvailability` se confirman en la ventana (el piloto mostró que `DipAvailability` no existe en un balanceador interno; en el público Standard sí). (3) El driver syslog necesita `/dev/log` (rsyslog): por eso es opt-in y reversible.

## 2. Modelo de amenazas (STRIDE, resumen)

| Amenaza | Vector | Control de esta spec |
| --- | --- | --- |
| **S**poofing | Otro host de la VNet se hace pasar por MongoDB o Redis | Certificado de servidor verificado contra la CA propia y el nombre (SAN); `tlsInsecure` nunca se usa |
| **T**ampering | Alterar consultas o respuestas en la VNet | TLS 1.2+; NSG `data-from-vm2` sin cambios |
| **R**epudiation | Un entorno usa las credenciales del otro | Usuario de Redis y de Mongo por entorno; Key Vault registra cada lectura con la identidad de la VM (diagnóstico opcional) |
| **I**nformation disclosure | Captura de tráfico; lectura de `.env` o historial; tráfico de un vault abierto a Internet | TLS; secretos solo en Key Vault y tmpfs; vault con red restringida y RBAC; la clave de la CA nunca sale de VM1 |
| **D**enial of service | Certificado vencido o vault inalcanzable | `check` a 30 días, certificados de 365; el despliegue falla cerrado sin tocar la API; la API en marcha no depende del vault |
| **E**levation of privilege | Un entorno comprometido lee o borra claves del otro; una VM lee todo el vault | ACL de Redis por prefijo y sin `@dangerous`; `Secrets User` de solo lectura (nunca `Officer` fuera de la ventana de importación); `purge protection` |

## 3. Costos (West US 2, tarifas públicas de nov-2026; confirmar en la calculadora)

| Concepto | USD al mes |
| --- | --- |
| Certificados propios, CA, ACL | 0 |
| Key Vault Standard: operaciones de secretos (≈ USD 0,03 por 10 000; con ≈ 60 secretos, 4 despliegues al día y 2 VMs ≈ 20 000 operaciones al mes) | ≈ 0,06 |
| Service endpoint de la subred | 0 |
| Identidad administrada | 0 |
| Margen (diagnóstico, más despliegues) | ≈ 1 |
| Log Analytics: ingesta ≤ 4,65 GB/mes (tope diario 0,15 GB) dentro de los 5 GB gratuitos; retención 30 días incluida | 0 |
| Azure Monitor Agent, regla de recolección, grupo de acción por correo (≤ 1 000 correos gratis) | 0 |
| Alertas de métrica (≈ 6 series, dentro de las 10 gratuitas) | 0 |
| Alertas de registros: 2 reglas con evaluación cada 15 min (tarifa pública ≈ 0,5 cada una; confirmar) | ≈ 1,0 |
| Defender for Cloud, Foundational CSPM (plan gratuito) | 0 |
| **Total estimado de la spec (Key Vault + observabilidad)** | **≈ USD 1–2 al mes; solo la observabilidad ≈ USD 1** |

## 4. Aplicación y reversión

Las guías (staging, con ventana, comprobaciones y reversión) están en `docs/seguridad/tls-interno-runbook.md` (fase 1) y `docs/seguridad/key-vault-runbook.md` (fase 2). Orden de la fase 1: respaldo → `DATA_TLS_ALLOW_PLAINTEXT` y fusión del código → `tls-init.sh init` → recrear MongoDB y Redis con el compose nuevo → `tls-init.sh env` + `vm1-push.sh ca` y `env` → recrear las APIs → verificar. La reversión restaura el compose anterior, `.env.pre-tls` y deja la excepción temporal activa.

## 5. Pruebas

- Unitarias: `internal/config` (política por entorno y por host, sin repetir la URI), `internal/platform/mongodb` y `redis` (CA válida, ausente, inválida; sin CA no cambia nada).
- Integración (`-tags=integration`, testcontainers): MongoDB con `requireTLS` y Redis con `tls-port` + ACL; certificados generados en la prueba (`internal/platform/tlstest`). Verifican que en claro, con otra CA o con un nombre fuera del SAN **falla**, y que con la CA correcta funcionan el límite, la caché, los scripts Lua y la revocación bajo el ACL.
- Scripts: `bash -n`, ejecución real de `tls-init.sh` en un contenedor Ubuntu y arranque de MongoDB y Redis con ese material y las banderas de Compose (replica set, healthchecks y rechazo del puerto en claro); para la fase 2, un IMDS y un Key Vault simulados (`tests/kv/`).
- IaC: `bicep build`, lint y `scripts/verify-ha-iac.mjs` (sin llamar a Azure).

## 6. Conformidad con la constitución

| Artículo | Verificación |
| --- | --- |
| I, XI | Spec propuesta y a la espera de aprobación; enmienda de costos (XIII.1) señalada en la spec §6. |
| II, III | MongoDB sigue siendo la fuente de verdad; solo `internal/platform/{mongodb,redis}` cambian de cliente; `domain` y `usecase` intactos. |
| VI | Secretos fuera del repositorio, de `argv` y de los registros; sin `float` ni datos personales nuevos. |
| VIII | Sin dependencias nuevas (`testcontainers-go` ya estaba; pasa de indirecta a directa en `go.mod`). |
| XIII | Solo `devops-mcp` aplica en las VMs; Key Vault por Bicep; cada llamada a Azure pide aprobación; no se borra nada. |
| XIV | MongoDB y Redis siguen sin puertos públicos; Redis nunca es fuente de verdad; la API sigue sin estado. |
| XV | Una PR por fase hacia `develop`; `@gestor-repo`/persona fusiona. |
