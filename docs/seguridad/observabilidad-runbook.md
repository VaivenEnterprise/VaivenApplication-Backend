# Runbook — Observabilidad de costo cero (spec 024, fase 3)

Alcance: staging y producción comparten las dos VMs, así que el agente y el workspace cubren ambos entornos. **Los cambios de Compose se aplican primero en staging**; producción solo con orden expresa. Cada llamada a Azure la aprueba una persona (Art. XIII.4); nada se borra.

```bash
C=<commit de feat/SPEC-24-Fase-3>
RG=rg-vaiven-ha; export RG
```

## 1. Qué se crea y qué cuesta

| Recurso | Detalle | Costo |
| --- | --- | --- |
| Log Analytics `<prefijo>-logs` | PerGB2018, 30 días, **tope diario 0,15 GB** (< 5 GB al mes gratuitos) | 0 |
| Azure Monitor Agent + regla de recolección | syslog (auth/authpriv Info; daemon/kern/syslog Warning; local1 = API) | 0 |
| Grupo de acción `<prefijo>-alerts` | correo (`VAIVEN_ALERT_EMAIL`) | 0 |
| Alerta `api-caida` | métrica `DipAvailability` < 100 del sondeo HTTPS del balanceador, por VM y puerto | 0 (≤ 10 series) |
| Alerta `vm-no-disponible` | métrica `VmAvailabilityMetric` < 1 en las dos VMs | 0 |
| Alerta `5xx` | ≥ 10 respuestas 5xx de la API en 15 min (registros) | ≈ 0,5 |
| Alerta `auth` | ≥ 30 `auth.login_failed` o cualquier `auth.refresh_reuse` en 15 min (registros) | ≈ 0,5 |
| Defender for Cloud | Foundational CSPM (Free); planes de pago fijados en Free | 0 |
| **Total estimado** | | **≈ USD 0–1 al mes** (confirmar en la calculadora y en Cost Management tras el primer mes) |

El tope diario detiene la ingesta del día al alcanzarse (sin cobro); las líneas de seguridad y los 5xx no compiten con el ruido porque los `request` normales se descartan en el agente.

## 2. Crear la infraestructura (sin corte)

```bash
export VAIVEN_ALERT_EMAIL=<correo del responsable>        # no se guarda en el repositorio
az deployment group what-if -g $RG -f infra/ha.bicep -p infra/params/ha.bicepparam
```

Esperado: **a crear** el workspace, la regla de recolección, 2 extensiones, 2 asociaciones, el grupo de acción y 4 alertas; el resto sin cambios (Key Vault, si ya existe, igual). Después `az deployment group create` con los mismos argumentos (tras aprobación). Defender (ámbito de suscripción):

```bash
az deployment sub what-if -l westus2 -f infra/security-free.bicep
az deployment sub create  -l westus2 -f infra/security-free.bicep
```

Esperado en el what-if: los 8 planes en `Free`; **si alguno hoy está en `Standard`, el what-if lo mostrará como cambio a Free: confirma con la persona responsable antes de crear**, porque desactiva esa protección de pago.

## 3. Verificar el agente (10 minutos después)

En Log Analytics → Registros:

```kusto
Heartbeat | where TimeGenerated > ago(15m) | summarize ultimo = max(TimeGenerated) by Computer
Syslog | where TimeGenerated > ago(15m) | summarize count() by Computer, Facility
```

Deben aparecer las dos VMs. Si la extensión falla en Ubuntu 24.04 arm64 (`az vm extension show … --query provisioningState`), las VMs no se afectan: reporta el error y las alertas de métrica siguen funcionando.

## 4. Logs de la API hacia Log Analytics (staging primero)

1. Asegura que la imagen con el logger JSON de staging esté desplegada (`/api/v1/meta` con la versión de este PR).
2. Instala la capa opt-in en la VM (rsyslog debe estar activo: `systemctl is-active rsyslog`):

   ```bash
   B=https://raw.githubusercontent.com/VaivenEnterprise/VaivenApplication-Backend/$C
   for vm in vaiven1-vm vaiven2-vm; do
     az vm run-command invoke -g $RG -n $vm --command-id RunShellScript --query "value[0].message" -o tsv --scripts \
       "systemctl is-active rsyslog && curl -fsSL $B/deploy/ha/logging-syslog.yml -o /opt/vaiven/staging/docker-compose.logging.yml && chown deploy:deploy /opt/vaiven/staging/docker-compose.logging.yml"
   done
   ```
3. Despliega (o recrea la API: `cd /opt/vaiven/staging && VAIVEN_ENV=staging API_IMAGE_TAG=$(cat current-tag) API_PORT=8443 docker compose -f docker-compose.yml -f docker-compose.logging.yml up -d --force-recreate api`). `docker logs vaiven-staging-api-1` debe seguir mostrando líneas.
4. Genera un evento y búscalo: un login con credenciales inválidas contra staging, luego

   ```kusto
   Syslog | where ProcessName startswith "vaiven-api" | where SyslogMessage has "security_event" | take 5
   ```
5. **Reversión:** borra `docker-compose.logging.yml` y recrea la API (vuelve a `json-file`).

## 5. Probar las alertas

- `api-caida`: detén un instante la API de **una** VM de staging (`docker stop vaiven-staging-api-1`) y espera ≈ 5 minutos: llega el correo; vuelve a arrancarla. (Hazlo en horario de bajo uso: el balanceador la saca del grupo.)
- `5xx` y `auth`: prueba manual con 30 intentos de login inválidos desde una IP de pruebas (el límite de tasa puede responder 429: aun así registra `auth.login_failed`); espera el ciclo de 15 min.
- Si una alerta no dispara, revisa la consulta en Registros (formato JSON, `ProcessName`) antes de tocar el umbral.

## 6. Operación

- **Cuota:** `Usage | where TimeGenerated > ago(7d) | summarize GB = sum(Quantity)/1000 by bin(TimeGenerated, 1d)`; si se acerca al tope, baja la facility `daemon` a Error o desactiva `auth` en Info.
- **Costo:** Cost Management → filtra por el workspace y las alertas; el primer mes debe leerse en 0–1 USD.
- **Apagar:** borrar las asociaciones y el workspace es una operación de Azure con aprobación; el Bicep no la hace.
- **Producción:** copiar el archivo de logs a `/opt/vaiven/production/` solo con orden expresa.
