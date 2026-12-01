# Migración a una cuenta nueva de Azure: dos VMs y balanceador público

Runbook para mudar staging y producción de la VM única (`vm-vaiven`, cuenta vieja) a una suscripción **nueva** (crédito de 200 USD) con **dos VMs y un balanceador de carga público**. Todo lo de este documento se **ejecuta a mano, en orden, por una persona**; el repositorio solo contiene la infraestructura como código y los scripts. Nada de esto se ha desplegado.

Escrito para la rama `feat/SPEC-18-migracion-dos-vm` (la spec 018 ya incluía el piloto de dos VMs; si el equipo prefiere una spec propia, p. ej. 022, solo cambia el nombre de la rama). Art. XIII (VM, Docker Compose, HTTPS forzoso, sin nginx), XIV (API sin estado, Redis nunca es fuente de verdad) y XV (sin secretos en el repositorio).

## 1. Diseño

```
                      Internet
                          │ 443 (producción) · 8443 (staging)
                          │ 80 (HTTP-01, solo VM1) · 2201/2202 (SSH, solo tu IP)
              ┌───────────▼────────────┐
              │ Load Balancer Standard │  IP pública estática + etiqueta DNS
              │ público, capa 4 (TCP)  │  sondeo HTTPS /healthz por puerto
              └─────┬────────────┬─────┘
                    │            │            VNet 10.20.0.0/16 · subred 10.20.1.0/24
        ┌───────────▼──┐   ┌─────▼────────────┐
        │ VM1 .10      │   │ VM2 .11          │
        │ API stg+prod │   │ API stg+prod     │
        │ MongoDB x2   │◄──┤ (solo API; usa   │
        │ Redis x2     │   │ MongoDB y Redis  │
        │ certbot      │──►│ de VM1)          │   cert y .env por SSH restringido
        └──────────────┘   └──────────────────┘
```

| Decisión | Detalle |
|---|---|
| Balanceador | Standard público, **capa 4**: no termina TLS; cada API sigue sirviendo HTTPS con su certificado (Art. XIII, sin nginx). Reglas TCP 443 y 8443 a las dos VMs, sondeo HTTPS a `/healthz` (existe en `internal/adapter/http/handler/health.go`, 200 mientras el proceso vive) por puerto, de modo que cada entorno sale del reparto por separado. |
| IP pública | Standard, **estática**, con etiqueta DNS `VAIVEN_DNS_LABEL`. La etiqueta `vaiven-staging` está atada a la cuenta vieja: usa otra (o libera la vieja al final). Las VMs no tienen IP pública. |
| Salida a internet | Regla de salida del balanceador (grupo por NIC). Sin ella las VMs no llegarían a GHCR, Let's Encrypt, Cloudinary ni al proveedor de IA. |
| SSH | Solo por reglas NAT del balanceador (**2201 → VM1**, **2202 → VM2**) y el NSG las limita a `VAIVEN_ADMIN_CIDR` (tu IP `/32`). `0.0.0.0/0` se rechaza (si el CIDR es abierto, `ha.bicep` lo reduce a la subred: falla cerrado; ver `scripts/verify-ha-iac.mjs`). El despliegue normal no usa SSH: usa Run Command. |
| Puerto 80 | Abierto **solo** para el desafío HTTP-01. La regla NAT lo envía a **VM1**; certbot escucha en el 80 solo mientras emite o renueva. |
| MongoDB y Redis | Solo en VM1, con autenticación y keyFile como hoy (**spec 024:** con TLS propio y ACL de Redis por entorno; ver `docs/seguridad/tls-interno-runbook.md`). Se publican en la **IP privada** de VM1 (nunca `0.0.0.0`): staging 27017/6379, producción 27117/6479 (`deploy/ha/data-publish-*.yml`). El NSG solo deja entrar a la IP de VM2 (`data-from-vm2`) y una regla `deny-data-from-others` (prioridad 200, antes de `AllowVnetInBound`) cierra el resto de la VNet. Nada es público. |
| API en VM2 | El mismo `deploy/docker-compose.yml`. Su `.env` es el de VM1 con `MONGO_URI` y `REDIS_URL` apuntando a la IP privada de VM1 y los puertos de arriba. Se usa `directConnection=true` porque el replica set se anunció como `mongo:27017`, un nombre que solo existe dentro de Compose en VM1. `remote-deploy.sh` con `ROLE=app` crea las redes de Compose vacías (`base_vaiven-net`, `vaiven-production-net`) que el compose exige como externas. |
| Estado (Art. XIV) | Verificado: límite de tasa, caché y revocación de sesiones van por los puertos de Redis (`internal/platform/redis`); las versiones en memoria (`MemoryLimiter`, `MemoryRevocations`) solo son para pruebas o modo degradado por réplica. No hay estado compartido en memoria que impida dos réplicas. Las subidas van a Cloudinary. |
| Certificado | Una etiqueta DNS = un certificado para los dos puertos. **Se emite en VM1** (HTTP-01 por NAT) y **VM1 lo copia a VM2** por SSH en la VNet: `deploy/certbot-deploy-hook.sh` llama a `deploy/ha/vm1-push.sh cert` tras cada emisión o renovación. VM2 lo recibe con un usuario sin shell (`vaivensync`) cuya llave solo puede ejecutar `deploy/ha/vm2-receive.sh` (`cert` y `env`), por sudo y con `restrict`. La API recarga el certificado sola en ≤ 1 min. |
| Red | `ha.bicep` crea todo en un grupo vacío (no referencia recursos existentes, a diferencia de `main.bicep`). Reutiliza `modules/pilot-vm.bicep` (Ubuntu 24.04, solo llave SSH, Trusted Launch, disco y NIC con `deleteOption`). El grupo de backends es **por NIC** (no por IP: Azure descartó las direcciones en línea de un grupo por IP en el piloto del 2026-11-19, y las reglas de salida lo exigen). |

Por qué no el piloto de la spec 018 (túneles mTLS): aquel diseño mantenía MongoDB y Redis sin puertos en VM1 y VM2 hablaba con ellos por túneles; era para una VM2 sin salida a internet. Aquí la persona aprobó publicar MongoDB y Redis en la IP privada de la VNet con NSG estricto y autenticación; es más simple y la VM2 sí tiene salida.

Riesgos de este diseño (aceptados al aprobarlo): VM1 sigue siendo un punto único de fallo para los datos y para la emisión del certificado (con VM1 caída, VM2 no tiene base de datos); el tráfico VM2 → MongoDB/Redis viaja en claro dentro de la VNet (con autenticación; el NSG impide que lo alcance otra cosa); MongoDB de un nodo, sin réplicas.

## 2. Costo mensual estimado

Precios de la API de precios minoristas de Azure, Linux, `westus2`, 730 h/mes, consultados el 2026-11-28; **verifica con la calculadora de Azure** antes de desplegar (cambian por región y fecha). La suscripción nueva **bloquea las VMs B x86** (`B2ats_v2` y similares) en todas las regiones, así que el despliegue usa **ARM (Ampere Altra)**: Ubuntu 24.04 `server-arm64`, imagen de la API `linux/arm64` y VMs sin Trusted Launch (las `B*ps_v2` no lo admiten; seguridad `Standard`).

| Recurso | Cantidad | USD/mes aprox. |
|---|---|---|
| VM1 `Standard_B2pls_v2` (2 vCPU, 4 GiB; datos: API stg+prod, MongoDB, Redis) | 1 | 24,5 |
| VM2 `Standard_B2pts_v2` (2 vCPU, 1 GiB; solo API) | 1 | 6,1 |
| Disco SO `StandardSSD_LRS` 32 GiB (E4) | 2 | 2 × 2,4 = 4,8 |
| Load Balancer Standard (5 reglas incluidas: 2 de balanceo + 1 de salida; las NAT no cuentan) | 1 | 18,3 |
| IP pública Standard estática | 1 | 3,7 |
| Datos procesados por el balanceador (0,005 USD/GB) y salida a internet (primeros 100 GB gratis) | — | ≈ 0–1 |
| **Total** | | **≈ 57** |

Con 200 USD de crédito alcanzan ≈ 3,5 meses de cómputo, **pero** los créditos de las cuentas nuevas suelen caducar a los 30 días: confirma la vigencia en *Portal → Suscripciones* y decide qué pasa al caducar (pasar a pago por uso o volver a la cuenta vieja). La VM vieja desasignada (§12) no cobra cómputo; sus discos (≈ 2 USD/mes) y su IP pública estática (≈ 3,7 USD/mes si se conserva) sí. VM1 lleva las bases (4 GiB) y VM2 solo la API (1 GiB, la que puede quedarse corta); si se ve presión, subir `vm2Size` a `Standard_B2pls_v2` (≈ 24,5 USD/mes) en `infra/params/ha.bicepparam` y volver a desplegar. MongoDB 7 y Redis 7 usan sus etiquetas oficiales multiarquitectura; MongoDB arm64 exige ARMv8.2-A, que Ampere Altra cumple.

## 3. Antes de empezar

- Una **ventana de mantenimiento** (la API vieja deja de recibir escrituras entre el respaldo final y el cambio de URL).
- Decisiones: etiqueta DNS nueva (`VAIVEN_DNS_LABEL`), tu IP de administración `/32` (`VAIVEN_ADMIN_CIDR`), llave SSH (`VAIVEN_SSH_PUBLIC_KEY` = contenido de la **pública**, p. ej. `~/.ssh/vaiven_azure.pub`), correo de contacto para Let's Encrypt.
- La rama con estos archivos debe estar **en GitHub** (los scripts se descargan por commit con `cloudshell-run.sh`). `C` = commit completo de `develop` que los incluya. Producción solo despliega commits de `main`.
- `jq`, `ssh`, `az` (≥ 2.50) y `bicep` locales o Azure Cloud Shell de la cuenta correspondiente.

## 4. Cuenta vieja: respaldo y traslado de secretos

**4.1 Respaldo cifrado de las dos bases, con copia fuera de la VM** (Cloud Shell de la cuenta VIEJA; `RG`/`VM` por omisión son `rg-vaiven`/`vm-vaiven`):

```bash
curl -fsSLO https://raw.githubusercontent.com/VaivenEnterprise/VaivenApplication-Backend/$C/scripts/cloudshell-run.sh
bash cloudshell-run.sh $C scripts/backup.sh production --offsite
bash cloudshell-run.sh $C scripts/backup.sh staging --offsite
```

Cada ejecución termina con `BACKUP_RESULT=ok`, los conteos por colección y dos líneas `fuera de la VM: cloudinary:vaiven/backups/<entorno>/<archivo>`. **Anota los dos `public_id` del `.enc`** (no son secretos). Para el respaldo definitivo: justo antes de la ventana, detén las APIs viejas para que no entren escrituras (`docker compose stop api` en `/opt/vaiven/staging` y `/opt/vaiven/production`, con `az vm run-command`) y repite los dos respaldos.

**4.2 Secretos a trasladar a mano** (no están en el repositorio y **no deben pasar por la salida de ningún comando**):

| Archivo en la VM vieja | Para qué |
|---|---|
| `/opt/vaiven/base/.env` | contraseñas de MongoDB y Redis de staging |
| `/opt/vaiven/staging/.env` | secretos de la API de staging (JWT, Cloudinary, IA) |
| `/opt/vaiven/production/data.env` | contraseñas de MongoDB y Redis de producción |
| `/opt/vaiven/production/.env` | secretos de la API de producción |
| `/opt/vaiven/secrets/mongo-keyfile`, `/opt/vaiven/production/secrets/mongo-keyfile` | keyFile de cada MongoDB |
| `/opt/vaiven/backup/backup.key` | frase de cifrado de los respaldos (también debe estar en el gestor de contraseñas del equipo) |

Se copian **a un archivo local** (la salida del `ssh` va a un archivo, no a la pantalla), con el SSH de la VM vieja, y se instalan en la nueva con **parámetros protegidos** (Azure no los devuelve):

```bash
umask 077; mkdir -p ~/vaiven-migracion && cd ~/vaiven-migracion
OLD=vaiven-staging.westus2.cloudapp.azure.com
ssh -i ~/.ssh/vaiven_azure azureuser@$OLD \
  'sudo tar -c -C /opt/vaiven base/.env staging/.env production/data.env production/.env secrets/mongo-keyfile production/secrets/mongo-keyfile backup/backup.key' \
  > secretos.tar
tar -tvf secretos.tar | awk '{print $NF}'   # solo nombres: deben ser 7 archivos
```

Si la VM vieja no tiene SSH abierto desde tu máquina, abre el 22 solo a tu IP por el tiempo del traslado y ciérralo al terminar; **no** leas los valores por Run Command.

Revisa sin imprimir valores si los `.env` mencionan el DNS viejo (CORS, URLs): `tar -xOf secretos.tar staging/.env | grep -c 'cloudapp.azure.com'`; si hay coincidencias, se corrigen en la VM nueva con `sed` (§8). Los secretos de producción y staging siguen siendo **distintos** entre sí (CA-02).

## 5. Cuenta nueva: infraestructura (Bicep)

```bash
az login            # cuenta nueva; la persona completa el inicio de sesión
az account set --subscription <id-de-la-suscripción-nueva>
az provider register --namespace Microsoft.Compute --wait
az provider register --namespace Microsoft.Network --wait
az vm list-usage -l westus2 -o table | grep -Ei 'Total Regional|Basv2|Bsv2'
```

**Cuota:** se necesitan **4 vCPU** (2 VMs × 2) en «Total Regional vCPUs» y en la familia `Bpsv2` (ARM). Las cuentas nuevas suelen traer 4–10; si falta, se pide en *Portal → Suscripciones → Uso y cuotas*. Si `B2pls_v2`/`B2pts_v2` no están disponibles en la región, prueba otra (p. ej. `eastus2`, parámetro `location`; la etiqueta DNS cambia de región).

```bash
export VAIVEN_DNS_LABEL=<etiqueta-nueva>
export VAIVEN_ADMIN_CIDR=<tu-IP-publica>/32
export VAIVEN_SSH_PUBLIC_KEY="$(cat ~/.ssh/vaiven_azure.pub)"
az group create -n rg-vaiven-ha -l westus2
az deployment group what-if -g rg-vaiven-ha -f infra/ha.bicep -p infra/params/ha.bicepparam
# Revisa: 2 VMs, 2 NIC, 2 discos, VNet, NSG, IP pública, LB. Nada fuera de rg-vaiven-ha.
az deployment group create -g rg-vaiven-ha -n vaiven-ha -f infra/ha.bicep -p infra/params/ha.bicepparam \
  --query properties.outputs
```

Salidas: `apiHost` (`<etiqueta>.westus2.cloudapp.azure.com`, es `AZURE_HOST`) y `vmNames` (`vaiven1-vm` = VM1/datos, `vaiven2-vm` = VM2/API). Comprueba que resuelve (`nslookup <apiHost>`).

Validación local previa, sin Azure: `bicep build infra/ha.bicep`, `bicep build-params infra/params/ha.bicepparam` (con las tres variables definidas) y `node scripts/verify-ha-iac.mjs ha.json ha-params.json` (lo corre también `.github/workflows/iac.yml`).

## 6. Preparar las dos VMs

Desde Cloud Shell o tu terminal, con la sesión de la cuenta nueva. Define `export RG=rg-vaiven-ha VM=vaiven1-vm` (VM1) o `VM=vaiven2-vm` (VM2) antes de cada `cloudshell-run.sh`.

```bash
# VM1: Docker, swap, certbot, keyFile (si no vino en el traslado, se genera)
VM=vaiven1-vm bash cloudshell-run.sh $C deploy/bootstrap.sh
# VM2: solo Docker y swap
VM=vaiven2-vm bash cloudshell-run.sh $C deploy/bootstrap.sh app
```

**Instala los secretos en VM1** (parámetro protegido; no se imprime nada; se borra el comando después):

```bash
cd ~/vaiven-migracion
az vm run-command create -g rg-vaiven-ha --vm-name vaiven1-vm --location westus2 \
  --name put-secrets --async-execution false --timeout-in-seconds 180 \
  --protected-parameters PAYLOAD="$(base64 -w0 < secretos.tar)" \
  --script 'cd /opt/vaiven && printf %s "$PAYLOAD" | base64 -d | tar -x --no-same-owner &&
chown deploy:deploy base/.env staging/.env production/data.env production/.env &&
chmod 600 base/.env staging/.env production/data.env production/.env &&
chown 999:999 secrets/mongo-keyfile production/secrets/mongo-keyfile && chmod 400 secrets/mongo-keyfile production/secrets/mongo-keyfile &&
install -d -m 0700 backup && chmod 600 backup/backup.key && ls -l base/.env staging/.env production/data.env production/.env backup/backup.key | awk "{print \$1,\$3,\$NF}"'
az vm run-command show -g rg-vaiven-ha --vm-name vaiven1-vm --name put-secrets --instance-view --query instanceView.output -o tsv
az vm run-command delete -g rg-vaiven-ha --vm-name vaiven1-vm --name put-secrets --yes
shred -u secretos.tar 2>/dev/null || rm -f secretos.tar
```

(El `ls` solo muestra permisos, dueño y nombre.) Después del `ls`, los `.env` de VM1 son los de la cuenta vieja: sirven tal cual, porque en VM1 la API sigue usando `mongo:27017` y `redis:6379` por la red de Compose.

**Bases de datos de VM1** (compose + capa de IP privada + replica set + usuario `vaiven_app`). Staging con el script nuevo; producción con el de siempre, más la capa:

```bash
B=https://raw.githubusercontent.com/VaivenEnterprise/VaivenApplication-Backend/$C
mkdir -p ~/vaiven-ha && cd ~/vaiven-ha
for f in deploy/base/docker-compose.yml deploy/ha/data-publish-staging.yml deploy/ha/data-publish-production.yml \
         deploy/ha/provision-staging-data.sh deploy/production/docker-compose.yml deploy/production/init-env.sh \
         deploy/production/provision-data.sh; do curl -fsSL "$B/$f" -o "$(basename "$(dirname "$f")")-$(basename "$f")"; done
sha256sum *-*   # compara con el PR
IP1=10.20.1.10
# staging
{ echo "VM1_PRIVATE_IP=$IP1"; echo "BASE_B64=$(base64 -w0 base-docker-compose.yml)"; echo "OVERRIDE_B64=$(base64 -w0 ha-data-publish-staging.yml)"; cat ha-provision-staging-data.sh; } > staging.payload.sh
az vm run-command invoke -g rg-vaiven-ha -n vaiven1-vm --command-id RunShellScript --scripts @staging.payload.sh --query "value[0].message" -o tsv
# producción
{ echo "VM1_PRIVATE_IP=$IP1"; echo "COMPOSE_B64=$(base64 -w0 production-docker-compose.yml)"; echo "INIT_B64=$(base64 -w0 production-init-env.sh)"; echo "OVERRIDE_B64=$(base64 -w0 ha-data-publish-production.yml)"; cat production-provision-data.sh; } > prod.payload.sh
az vm run-command invoke -g rg-vaiven-ha -n vaiven1-vm --command-id RunShellScript --scripts @prod.payload.sh --query "value[0].message" -o tsv
```

Esperado: `mongo: healthy`, `primario: true`, usuario `vaiven_app` creado, «capa de dos VMs aplicada». Como `data.env` y `.env` vinieron del traslado, `provision-data.sh` dice `EXISTE` y no genera secretos nuevos. Si por error exportaste `VM1_PRIVATE_IP` con otra IP, corrige la línea `VM1_PRIVATE_IP=` en `base/.env` y `production/data.env`.

## 7. Restaurar las bases (VM1 vacía)

Antes de arrancar ninguna API (la base debe estar **vacía**). `scripts/restore.sh` tiene ahora `--into <production|staging>`, que restaura en la base **real** (`vaiven_prod` / `vaiven_staging`) solo si: el respaldo es de esa misma base, la base destino tiene 0 documentos y no se usa `--drop`; compara los conteos con el manifiesto y no borra nada. Sin `--into` sigue restaurando solo en `vaiven_restore_*`. El `.env` del entorno aporta las credenciales de Cloudinary (misma cuenta de Cloudinary que antes).

```bash
VM=vaiven1-vm RG=rg-vaiven-ha bash cloudshell-run.sh $C scripts/restore.sh cloudinary:vaiven/backups/production/<archivo>.enc --into production
VM=vaiven1-vm RG=rg-vaiven-ha bash cloudshell-run.sh $C scripts/restore.sh cloudinary:vaiven/backups/staging/<archivo>.enc --into staging
```

Cada una debe terminar con `0 diferencias` y `RESTORE_RESULT=ok` (conteo por colección igual al del respaldo). Si dice que la base no está vacía, **detente**: no se restaura sobre datos existentes. Compara además los conteos con los que imprimió el respaldo de §4.1. Después, la API creará índices y validadores de esquema al arrancar.

## 8. Certificado, sincronización VM1 → VM2 y `.env` de VM2

**8.1 Llave de sincronización** (la privada nunca sale de VM1; solo viaja la pública):

```bash
VM=vaiven1-vm RG=rg-vaiven-ha bash cloudshell-run.sh $C deploy/ha/vm1-push.sh setup 10.20.1.10 10.20.1.11   # imprime la llave PÚBLICA
VM=vaiven2-vm RG=rg-vaiven-ha bash cloudshell-run.sh $C deploy/ha/vm2-receive.sh --install "ssh-ed25519 AAAA...<la pública de arriba>"
```

**8.2 Certificado en VM1** (HTTP-01 por la regla NAT del 80; el DNS ya apunta al balanceador):

```bash
VM=vaiven1-vm RG=rg-vaiven-ha bash cloudshell-run.sh $C deploy/ha/issue-cert.sh <apiHost> <correo-del-proyecto>
```

Debe imprimir `CERT_RESULT=ok`. Si falla, revisa que el DNS resuelva a la IP del balanceador y que el NSG tenga `acme-http-01`. Con los límites de Let's Encrypt (50 certificados por dominio registrado y semana, 5 duplicados), no repitas el intento en bucle; `cloudapp.azure.com` es un dominio compartido: si ves «too many certificates», espera o usa `--staging` para ensayar.

Nada se copia a `/opt/vaiven/certs` ni a VM2 todavía: lo hace el primer despliegue (§9) con el hook, que ya sabe enviar el certificado a VM2. Renovación: `certbot.timer` en VM1 → el hook copia a `/opt/vaiven/certs` y llama a `vm1-push.sh cert`. Revisa con `certbot renew --dry-run` (el puerto 80 sigue abierto por NAT). Si el envío a VM2 falla, el hook solo avisa: repítelo con `AZURE_HOST=<apiHost> bash /opt/vaiven/ha/vm1-push.sh cert`; el certificado dura 90 días y se renueva a los 60, hay margen.

**8.3 `.env` de VM2** (adaptados desde VM1 por la VNet, sin imprimir nada):

```bash
VM=vaiven1-vm RG=rg-vaiven-ha bash cloudshell-run.sh $C deploy/ha/vm1-push.sh env staging
VM=vaiven1-vm RG=rg-vaiven-ha bash cloudshell-run.sh $C deploy/ha/vm1-push.sh env production
```

Cada una responde «recibido /opt/vaiven/<entorno>/.env (600)». Reescribe solo `MONGO_URI` (host `10.20.1.10`, puerto 27017 o 27117, `directConnection=true`, mismo `authSource`) y `REDIS_URL` (host `10.20.1.10`, 6379 o 6479). Repítelo cuando cambies un secreto en VM1 (las APIs de VM1 y VM2 deben tener los mismos JWT y claves). Si hay variables con el DNS viejo, corrígelas antes en VM1.

## 9. OIDC de GitHub, variables y primer despliegue

La identidad de la cuenta vieja no existe en la nueva: se recrea (`docs/devsecops.md` §«Pasos humanos», con VMs nuevas). En la cuenta NUEVA, Git Bash (`export MSYS_NO_PATHCONV=1` en Windows):

```bash
SUB=$(az account show --query id -o tsv)
RGID=$(az group show -n rg-vaiven-ha --query id -o tsv)
APP_ID=$(az ad app create --display-name gh-vaiven-deploy-staging --query appId -o tsv)
SP_OID=$(az ad sp create --id "$APP_ID" --query id -o tsv)
printf '%s' '{"name":"github-env-staging","issuer":"https://token.actions.githubusercontent.com","subject":"repo:VaivenEnterprise/VaivenApplication-Backend:environment:staging","audiences":["api://AzureADTokenExchange"]}' > fic.json
az ad app federated-credential create --id "$APP_ID" --parameters @fic.json
printf '{"Name":"Vaiven VM Run Command","Description":"Leer las VMs y ejecutar Run Command (despliegue desde GitHub Actions)","Actions":["Microsoft.Compute/virtualMachines/read","Microsoft.Compute/virtualMachines/runCommand/action"],"AssignableScopes":["/subscriptions/%s/resourceGroups/rg-vaiven-ha"]}' "$SUB" > role.json
az role definition create --role-definition @role.json
for vm in vaiven1-vm vaiven2-vm; do
  az role assignment create --assignee-object-id "$SP_OID" --assignee-principal-type ServicePrincipal \
    --role "Vaiven VM Run Command" --scope "$(az vm show -g rg-vaiven-ha -n $vm --query id -o tsv)"
done
rm -f fic.json role.json
echo "AZURE_CLIENT_ID=$APP_ID"; az account show --query "{AZURE_TENANT_ID:tenantId, AZURE_SUBSCRIPTION_ID:id}" -o yaml
```

Variables de repositorio de GitHub (*Settings → Secrets and variables → Actions → Variables*; no son secretos):

| Variable | Valor |
|---|---|
| `AZURE_CLIENT_ID`, `AZURE_TENANT_ID`, `AZURE_SUBSCRIPTION_ID` | los de la cuenta nueva (sustituyen a los viejos) |
| `AZURE_RESOURCE_GROUP` | `rg-vaiven-ha` |
| `AZURE_VM_NAMES` | `vaiven1-vm vaiven2-vm` (la de datos **primero**) |
| `AZURE_HOST` | el `apiHost` de §5 |
| `STAGING_URL` | `https://<apiHost>:8443` (lo usan `smoke.yml`, `zap.yml`, `load.yml`) |
| `IMAGE_PLATFORM` | `linux/arm64` (las VMs son Ampere). Sin la variable, `deploy-staging.yml` y `ci.yml` construyen `linux/amd64` (cuenta vieja). El Dockerfile compila de forma cruzada sin QEMU |

Primer despliegue de staging: *Actions → Deploy staging → Run workflow* (rama `develop`). El workflow despliega **VM1 y luego VM2** (`ROLE=data` y `ROLE=app`), por Run Command, con la imagen firmada por digest; si una VM falla y vuelve a la anterior, no sigue con la otra. En VM1 `remote-deploy.sh` instala el hook de certbot y copia el certificado a `/opt/vaiven/certs` y a VM2 (por eso §8.1 va antes); en VM2 exige que el certificado ya haya llegado.

Producción: *Actions → Deploy production → Run workflow* (rama `main`), con imagen firmada y verificada por digest y aprobación del entorno `production` (spec 018, T032). Antes, una sola vez y a mano: entorno `production` con revisores, credencial federada `repo:VaivenEnterprise/VaivenApplication-Backend:environment:production` (y la variante con IDs inmutables `repo:VaivenEnterprise@342270598/VaivenApplication-Backend@1441499907:environment:production`) con el rol `Vaiven VM Run Command` en las dos VMs, y las variables **del entorno** `AZURE_CLIENT_ID`, `AZURE_TENANT_ID`, `AZURE_SUBSCRIPTION_ID`, `AZURE_RESOURCE_GROUP`, `AZURE_VM_NAMES`, `AZURE_HOST`. Comandos y detalle: `docs/despliegue.md` §6. `scripts/deploy-production.sh --rollback` queda solo como reversión de emergencia desde Cloud Shell.

## 10. Cambiar la URL

1. App móvil (Expo): variable de URL base de la API → `https://<apiHost>` (producción, 443) y `https://<apiHost>:8443` (staging). Publica una build/actualización nueva; hasta entonces la app vieja sigue apuntando a la VM vieja.
2. Repositorio: el valor por defecto `vaiven-staging.westus2.cloudapp.azure.com` sigue en `scripts/smoke.sh` (ejemplo), `scripts/deploy*.sh`, `.github/workflows/{smoke,zap,load}.yml` y `docs/*` como respaldo; en los workflows manda la variable `STAGING_URL`/`AZURE_HOST`. Cuando la cuenta vieja se retire, un PR cambia esos valores por defecto.
3. `CORS_ALLOWED_ORIGINS` y cualquier variable con el DNS viejo en los `.env`.
4. Alertas y observabilidad (`infra/terraform/observability`, `scripts/notify-alert.sh`): apunta los monitores a la URL nueva.

## 11. Humo y comprobaciones

```bash
H=<apiHost>
# Por el balanceador (reparte entre VM1 y VM2), con certificado válido (sin -k):
bash scripts/smoke.sh https://$H:8443
curl -fsS https://$H/healthz && curl -fsS https://$H:8443/api/v1/meta | jq -r '.environment,.version'
# Cada VM por separado, desde la propia VM, con el nombre real del certificado:
for vm in vaiven1-vm vaiven2-vm; do
  az vm run-command invoke -g rg-vaiven-ha -n $vm --command-id RunShellScript --query "value[0].message" -o tsv --scripts \
   "for p in 8443 443; do curl -fsS --resolve $H:\$p:127.0.0.1 https://$H:\$p/readyz; echo; done"
done
```

`/readyz` debe dar `ready` en las dos VMs (Mongo alcanzado desde VM2 por la VNet; `redis: ok`). Prueba también que **no hay exposición no deseada**, desde fuera: los puertos `27017`, `27117`, `6379`, `6479`, `22` en `<apiHost>` no responden (solo el 80, 443, 8443, 2201 y 2202 existen en el balanceador; el 2201/2202 solo para tu IP), y que apagar la API de una VM (`docker stop vaiven-staging-api-1`) no corta el servicio: tras ≈ 30 s el balanceador la saca (`numberOfProbes: 2` × 15 s). Corre `smoke.yml` y revisa el resumen del workflow de despliegue.

## 12. Retirar la cuenta vieja (desasignar, no borrar)

Solo cuando la app, el smoke y el humo de producción estén en verde en la cuenta nueva y haya pasado el tiempo que el equipo decida:

```bash
# Cuenta VIEJA
az vm deallocate -g rg-vaiven -n vm-vaiven    # sin cómputo; conserva discos, red e IP
az vm show -g rg-vaiven -n vm-vaiven -d --query powerState -o tsv   # «VM deallocated»
```

**No borres** el grupo ni los discos hasta tener un respaldo restaurable de la cuenta nueva (§4.1 repetido ahí con `--offsite`, y `restore.sh` sin `--into` para probar) y la aprobación de la persona responsable. La VM desasignada sigue siendo el plan de vuelta atrás: arrancarla con `az vm start` y volver a poner la URL anterior. Anótalo en `memoria.md`.

## 13. Rollback y tareas posteriores

| Situación | Acción |
|---|---|
| La API nueva falla tras el despliegue | `Deploy staging` con `rollback` (recorre VM1 y VM2) o `scripts/deploy-production.sh --rollback` con `VMS`. |
| Falla la migración antes de cambiar la URL | Nada que deshacer: la VM vieja sigue siendo la que sirve; borra `rg-vaiven-ha` (con aprobación) o déjalo. |
| Falla tras cambiar la URL | Vuelve la URL de la app y arranca la VM vieja (§12). Los datos escritos en la nueva no se recuperan solos: haz un respaldo en la nueva antes y restáuralo si hace falta. |
| VM1 cae | VM2 sirve pero sin base: `/readyz` da 503 y el balanceador la saca; reinicia VM1 (`az vm restart`) y espera. Una VM de datos redundante es trabajo futuro. |

Pendientes fuera de este PR: actualizar `scripts/smoke.sh`, `scripts/pilot/pilot.sh` y los demás valores por defecto del DNS viejo cuando se retire; anotar en `memoria.md` lo aprendido en la ejecución real (qué cuota se pidió, costo real a los 7 días); decidir si se mantiene el piloto de túneles mTLS (spec 018) o se retira.
