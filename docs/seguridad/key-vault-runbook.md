# Runbook — Key Vault con identidad administrada (spec 024, fase 2; cierra la mitad de H5)

Alcance: **staging**. Producción repite los pasos y **solo se aplica con orden expresa** (§8). Cada llamada a Azure la aprueba una persona (Art. XIII.4); nada se borra. El JWT sigue siendo HS256 (`JWT_ACCESS_SECRET`, ahora guardado en Key Vault); ES256 con `kid` es la fase 4.

```bash
C=<commit de feat/SPEC-24-Fase-2>   # raw.githubusercontent.com acepta cualquier commit del repositorio
RG=rg-vaiven-ha; export RG
run1() { VM=vaiven1-vm bash cloudshell-run.sh "$C" "$@"; }
```

## 1. Qué cambia

| Pieza | Antes | Después |
| --- | --- | --- |
| Secretos de la API | `/opt/vaiven/<entorno>/.env` en disco, en cada VM | Key Vault (un secreto por variable: `staging-JWT-ACCESS-SECRET`, …); la VM genera `/run/vaiven/<entorno>.env` en tmpfs (600) en cada despliegue |
| Identidad | `.env` copiado a mano a VM2 | Identidad administrada de cada VM con `Key Vault Secrets User` solo sobre el vault |
| Red del vault | — | `defaultAction: Deny`; solo la subred de las VMs (service endpoint) y la IP de administración |
| Despliegue | `remote-deploy.sh` lee `.env` | `SECRETS_SOURCE=keyvault`: `kv-fetch.sh` → tmpfs → `docker compose --env-file`; con `env` (por omisión) nada cambia |

Riesgo residual: Docker conserva una copia del env en la configuración del contenedor (`docker inspect`). Se cierra en la fase 4.

## 2. Decisiones previas (spec §6)

- Protección contra purga: **irreversible** una vez activa; retención del borrado suave 90 días.
- Costo ≈ USD 1/mes (plan §3). El Art. XIII.1 describe la cuenta gratuita: confirma la enmienda de costos.
- Quién concede (§4.2) y retira (§6) el rol de importación.

## 3. Crear el vault (what-if primero, sin corte)

La infraestructura sale de `infra/ha.bicep` (módulos nuevos: Key Vault, *service endpoint* de la subred, identidad de las dos VMs). Desde Cloud Shell, con los mismos parámetros del despliegue original (`VAIVEN_DNS_LABEL`, `VAIVEN_ADMIN_CIDR`, `VAIVEN_SSH_PUBLIC_KEY`) y, opcional, `VAIVEN_KV_ADMIN_OID` (tu id de objeto: `az ad signed-in-user show --query id -o tsv`):

```bash
az deployment group what-if -g $RG -f infra/ha.bicep -p infra/params/ha.bicepparam
```

Esperado: **a crear** el vault, 2–3 asignaciones de rol, la identidad de cada VM y el *service endpoint* en la subred; **sin** borrados ni cambios de tamaño de VM, disco o red más allá de esas propiedades. Si el what-if muestra cambios en las VMs distintos de `identity`, **detente**. Después `az deployment group create` con los mismos argumentos (tras aprobación).

Anota `keyVaultName` de las salidas. En ambas VMs, escribe el nombre (no es secreto):

```bash
for vm in vaiven1-vm vaiven2-vm; do az vm run-command invoke -g $RG -n $vm --command-id RunShellScript --scripts "install -d -m 0755 /opt/vaiven/ha; echo KEYVAULT_NAME=<keyVaultName> >/opt/vaiven/ha/keyvault.conf"; done
```

Comprueba que cada VM obtiene un token y llega al vault (sin imprimirlo):

```bash
run1 deploy/kv-verify.sh staging   # aún no hay secretos: debe fallar con «FALTA_EN_KV», no con error de red o de permisos
```

(Un 403 de red indica que falta el *service endpoint* o la regla de subred; un 403 de permisos, la asignación de rol: pueden tardar unos minutos.)

## 4. Importar los secretos (ventana corta, sin corte de servicio)

1. **Respaldo del `.env`** (las dos VMs ya lo tienen): `cp -p /opt/vaiven/staging/.env /opt/vaiven/staging/.env.pre-kv` (600).
2. **Conceder escritura a VM1** solo para la importación: despliega de nuevo con `VAIVEN_KV_IMPORT=true` (el módulo agrega `Secrets Officer` a VM1) o asigna el rol a mano (`az role assignment create --assignee-object-id <principalId de VM1> --assignee-principal-type ServicePrincipal --role "Key Vault Secrets Officer" --scope <id del vault>`). Espera ≈ 2 min a que se propague.
3. **Simulacro**: `run1 deploy/kv-import.sh staging --dry-run` → lista **nombres** y el total; revisa que no haya variables inesperadas.
4. **Importar**: `run1 deploy/kv-import.sh staging` → «N secretos escritos». Es idempotente (repetirlo no crea versiones nuevas).
5. **Verificar**: `run1 deploy/kv-verify.sh staging` → todas `OK` y «0 problemas».
6. **Retirar la escritura**: redespliega con `VAIVEN_KV_IMPORT=false` (o `az role assignment delete`). Comprueba que `kv-import.sh` ya recibe `HTTP 403`.

## 5. Usarlo en un despliegue (staging)

1. Variable del repositorio `SECRETS_SOURCE=keyvault` (Settings → Variables). Sin ella, todo sigue con `.env`.
2. Dispara un despliegue de la misma imagen. `remote-deploy.sh` instala los scripts en `/opt/vaiven/bin`, ejecuta `kv-fetch.sh`, y arranca con `docker compose --env-file /run/vaiven/staging.env`.
3. **Verifica** en cada VM: `ls -l /run/vaiven/staging.env` (600, root), `kv-verify.sh staging` con «GENERADO … coincide», `/readyz` = `ready`. `grep -c JWT_ACCESS_SECRET /opt/vaiven/staging/.env` puede seguir siendo 1: el `.env` ya no se lee, se conserva como copia hasta el §7.
4. **Prueba de fallo cerrado** (opcional, en ventana): quita un secreto obligatorio en una copia del vault o corta la red del vault y despliega: debe fallar con «Key Vault no entregó los secretos» **sin reiniciar** la API en marcha.

Comprobar `docker compose config` antes del primer despliegue: `cd /opt/vaiven/staging && VAIVEN_ENV=staging API_IMAGE_TAG=$(cat current-tag) API_PORT=8443 VAIVEN_ENV_FILE=/run/vaiven/staging.env docker compose --env-file /run/vaiven/staging.env config | grep -c MONGO_URI` debe dar 1 (el `env_file` con interpolación se resuelve).

## 6. Reversión

- **Inmediata:** quita la variable `SECRETS_SOURCE` (o ponla en `env`) y vuelve a desplegar: se usa `.env` otra vez (no se ha tocado).
- **Rol de importación:** retirarlo siempre (§4.6).
- **Vault:** no se borra (protección contra purga). Para dejarlo sin uso basta quitar los roles; los secretos importados se pueden deshabilitar.

## 7. Retirar el `.env` (solo cuando la persona responsable lo apruebe; fase 4)

Antes de borrar `.env` hay que adaptar lo que aún lo lee: `scripts/vm-admin.sh`, `scripts/set-ai-key.sh`, `scripts/set-reco.sh`, `scripts/backup.sh`/`restore.sh` (credenciales de Cloudinary) y `deploy/ha/vm1-push.sh env` (VM2 ya no necesitaría el envío). Hasta entonces el `.env` convive con Key Vault y el criterio de cierre completo de H5 («ningún secreto en `/opt/vaiven/*/.env`») queda pendiente.

## 8. Cambios de un secreto y rotación

- Cambiar un valor: actualiza el `.env` y repite `kv-import.sh` (o, con `Secrets Officer`, `az keyvault secret set`); luego un despliegue (o `--force-recreate api`) para que la API lo tome.
- Rotar `JWT_ACCESS_SECRET` (HS256 sin `kid`) invalida al instante los tokens de acceso (la app renueva con su refresh). La rotación sin corte con ES256 y `kid`, y la subida de `staging-JWT-SIGNING-KEY` y `staging-JWT-SIGNING-KID` con `kv-import.sh`, están en [`rotacion-jwt-es256.md`](rotacion-jwt-es256.md).
- Producción (solo con orden): secretos `production-*`, mismos pasos con `ENV_NAME=production`, `vars.SECRETS_SOURCE_PRODUCTION` y su propia ventana.
