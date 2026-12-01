using '../ha.bicep'

// Modo «dos VMs + balanceador público» (cuenta nueva). Los datos personales no
// van en el repositorio: la IP de administración, la llave pública y la etiqueta
// DNS se leen del entorno del shell al desplegar (docs/migracion-cuenta-nueva.md).
// Sin valor por defecto: si falta una variable, `bicep build-params` falla. Un
// CIDR de administración abierto (0.0.0.0/0, '*' o más amplio que /24) no abre
// SSH: ha.bicep lo reduce a la subred (fallo cerrado) y scripts/verify-ha-iac.mjs
// lo comprueba.
param location = 'westus2'
param namePrefix = 'vaiven'
// ARM (Ampere Altra) en westus2: la suscripción nueva bloquea las B x86. Estas SKU
// no admiten Trusted Launch (TrustedLaunchDisabled), por eso securityType Standard.
param vm1Size = 'Standard_B2pls_v2'
param vm2Size = 'Standard_B2pts_v2'
param imageSku = 'server-arm64'
param securityType = 'Standard'
param dnsLabel = readEnvironmentVariable('VAIVEN_DNS_LABEL')
param adminSourceCidr = readEnvironmentVariable('VAIVEN_ADMIN_CIDR')
param sshPublicKey = readEnvironmentVariable('VAIVEN_SSH_PUBLIC_KEY')
// Key Vault (spec 024, fase 2). Sin secretos: el administrador es un id de objeto de
// Entra ID (opcional) y la ventana de importación está apagada salvo que se pida.
param keyVaultAdminObjectId = readEnvironmentVariable('VAIVEN_KV_ADMIN_OID', '')
param keyVaultImportWindow = readEnvironmentVariable('VAIVEN_KV_IMPORT', 'false') == 'true'
// Observabilidad (spec 024, fase 3): el correo no se guarda en el repositorio.
param alertEmail = readEnvironmentVariable('VAIVEN_ALERT_EMAIL', '')
