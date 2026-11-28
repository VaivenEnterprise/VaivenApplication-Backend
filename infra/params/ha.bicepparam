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
param dnsLabel = readEnvironmentVariable('VAIVEN_DNS_LABEL')
param adminSourceCidr = readEnvironmentVariable('VAIVEN_ADMIN_CIDR')
param sshPublicKey = readEnvironmentVariable('VAIVEN_SSH_PUBLIC_KEY')
