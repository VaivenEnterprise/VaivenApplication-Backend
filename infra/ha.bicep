targetScope = 'resourceGroup'

// Modo «dos VMs + balanceador público» para la cuenta NUEVA de Azure
// (docs/migracion-cuenta-nueva.md). Crea todo desde cero en un grupo vacío; a
// diferencia de main.bicep (inventario de recursos existentes) no referencia nada
// previo. Parámetros: infra/params/ha.bicepparam. Reutiliza modules/pilot-vm.bicep
// (VM Ubuntu 24.04 arm64, SSH por llave, disco y NIC con deleteOption).

@description('Región de todos los recursos.')
param location string = 'westus2'

@description('Prefijo de nombres. Las VMs quedan <prefijo>1-vm y <prefijo>2-vm.')
@minLength(3)
@maxLength(16)
param namePrefix string = 'vaiven'

@description('Etiqueta DNS de la IP pública (nombre del certificado: <etiqueta>.<region>.cloudapp.azure.com). La etiqueta vaiven-staging de la cuenta vieja no se puede reutilizar mientras exista allí.')
@minLength(3)
@maxLength(63)
param dnsLabel string

@description('CIDR único autorizado para SSH (por las reglas NAT 2201/2202). Una IP /32 de preferencia; 0.0.0.0/0 se rechaza.')
param adminSourceCidr string

@description('Llave pública SSH (solo la pública) del administrador.')
@minLength(64)
param sshPublicKey string

@description('Tamaño de VM1 (datos: API stg+prod, MongoDB, Redis). ARM Ampere: la suscripción nueva bloquea las B x86 (B2ats_v2).')
param vm1Size string = 'Standard_B2pls_v2'

@description('Tamaño de VM2 (solo API).')
param vm2Size string = 'Standard_B2pts_v2'

@description('Seguridad de las VMs. Las SKU B*ps_v2 (Ampere) no admiten Trusted Launch: Standard. Con una SKU x86 usar TrustedLaunch.')
param securityType 'TrustedLaunch' | 'Standard' = 'Standard'

@description('Disco del SO en GiB (32 = tamaño E4).')
param osDiskSizeGb int = 32

@description('SKU de la imagen Ubuntu 24.04 (generación 2). server-arm64 para Ampere; server para x86.')
param imageSku string = 'server-arm64'

@description('Versión de la imagen. latest, porque una versión exacta cambia por región y fecha.')
param imageVersion string = 'latest'

@description('Usuario administrador (solo llave SSH, sin contraseña).')
param adminUsername string = 'azureuser'

param vnetCidr string = '10.20.0.0/16'
param subnetCidr string = '10.20.1.0/24'
@description('IP privada fija de VM1 (API + MongoDB + Redis). Azure reserva .0 a .3.')
param vm1PrivateIp string = '10.20.1.10'
@description('IP privada fija de VM2 (API; usa MongoDB y Redis de VM1).')
param vm2PrivateIp string = '10.20.1.11'

@description('Puertos HTTPS de la API: producción y staging (Art. XIII.6).')
param apiPorts array = [
  443
  8443
]

@description('Puertos de MongoDB y Redis de VM1, solo para VM2: staging 27017/6379, producción 27117/6479 (deploy/ha).')
param dataPorts array = [
  27017
  27117
  6379
  6479
]

@description('Nombre del Key Vault (3 a 24 caracteres, único en Azure). Por omisión, derivado del grupo de recursos.')
param keyVaultName string = take('${namePrefix}kv${uniqueString(resourceGroup().id)}', 24)

@description('Objeto de Entra ID de quien administra los secretos (rol Secrets Officer). Vacío = se concede a mano.')
param keyVaultAdminObjectId string = ''

@description('true solo durante la importación de los .env (VM1 recibe Secrets Officer). Volver a desplegar con false.')
param keyVaultImportWindow bool = false

@description('Correo que recibe las alertas de observabilidad (spec 024, fase 3). Vacío = sin destinatario.')
param alertEmail string = ''

var tags = {
  project: 'vaiven'
  purpose: 'two-vm-staging-production'
}
// Cerrado por defecto: si el CIDR de administración es 0.0.0.0/0, '*' o más amplio
// que /24, SSH queda solo para la subred (nunca abierto a internet). La validación
// completa (assert) vive en infra/params/ha.bicepparam.
var adminCidrParts = split(adminSourceCidr, '/')
var adminCidrSafe = length(adminCidrParts) == 2 && !startsWith(adminSourceCidr, '0.') && int(adminCidrParts[1]) >= 24
var safeAdminCidr = adminCidrSafe ? adminSourceCidr : subnetCidr
var vm1Prefix = '${namePrefix}1'
var vm2Prefix = '${namePrefix}2'

module network './modules/ha-network.bicep' = {
  name: '${namePrefix}-network'
  params: {
    namePrefix: namePrefix
    location: location
    tags: tags
    vnetCidr: vnetCidr
    subnetCidr: subnetCidr
    vm1PrivateIp: vm1PrivateIp
    vm2PrivateIp: vm2PrivateIp
    apiPorts: apiPorts
    dataPorts: dataPorts
    adminSourceCidr: safeAdminCidr
  }
}

module balancer './modules/ha-load-balancer.bicep' = {
  name: '${namePrefix}-balancing'
  params: {
    namePrefix: namePrefix
    location: location
    tags: tags
    dnsLabel: dnsLabel
    apiPorts: apiPorts
  }
}

module nic1 './modules/ha-nic.bicep' = {
  name: '${vm1Prefix}-nic'
  params: {
    name: '${vm1Prefix}-nic'
    location: location
    tags: tags
    subnetId: network.outputs.subnetId
    privateIp: vm1PrivateIp
    backendPoolId: balancer.outputs.poolId
    natRuleIds: balancer.outputs.natVm1Ids
  }
}

module nic2 './modules/ha-nic.bicep' = {
  name: '${vm2Prefix}-nic'
  params: {
    name: '${vm2Prefix}-nic'
    location: location
    tags: tags
    subnetId: network.outputs.subnetId
    privateIp: vm2PrivateIp
    backendPoolId: balancer.outputs.poolId
    natRuleIds: balancer.outputs.natVm2Ids
  }
}

module vm1 './modules/pilot-vm.bicep' = {
  name: '${vm1Prefix}-compute'
  params: {
    namePrefix: vm1Prefix
    location: location
    tags: tags
    nicId: nic1.outputs.nicId
    vmSize: vm1Size
    osDiskSizeGb: osDiskSizeGb
    osDiskSku: 'StandardSSD_LRS'
    imageSku: imageSku
    imageVersion: imageVersion
    adminUsername: adminUsername
    sshPublicKey: sshPublicKey
    securityType: securityType
    systemAssignedIdentity: true
  }
}

module vm2 './modules/pilot-vm.bicep' = {
  name: '${vm2Prefix}-compute'
  params: {
    namePrefix: vm2Prefix
    location: location
    tags: tags
    nicId: nic2.outputs.nicId
    vmSize: vm2Size
    osDiskSizeGb: osDiskSizeGb
    osDiskSku: 'StandardSSD_LRS'
    imageSku: imageSku
    imageVersion: imageVersion
    adminUsername: adminUsername
    sshPublicKey: sshPublicKey
    securityType: securityType
    systemAssignedIdentity: true
  }
}

// Key Vault (spec 024, fase 2): último módulo. Solo las dos VMs leen secretos.
module keyVault './modules/ha-keyvault.bicep' = {
  name: '${namePrefix}-keyvault'
  params: {
    name: keyVaultName
    location: location
    tags: tags
    subnetId: network.outputs.subnetId
    adminIps: adminCidrSafe ? [
      endsWith(adminSourceCidr, '/32') ? first(split(adminSourceCidr, '/')) : adminSourceCidr
    ] : []
    vm1PrincipalId: vm1.outputs.principalId
    vm2PrincipalId: vm2.outputs.principalId
    adminObjectId: keyVaultAdminObjectId
    importWindow: keyVaultImportWindow
    // Auditoría del vault (AuditEvent) hacia el workspace de la fase 3.
    logAnalyticsWorkspaceId: observability.outputs.workspaceId
  }
}

// Observabilidad de costo cero (spec 024, fase 3): último módulo.
module observability './modules/ha-observability.bicep' = {
  name: '${namePrefix}-observability'
  params: {
    namePrefix: namePrefix
    location: location
    tags: tags
    vmNames: [
      '${vm1Prefix}-vm'
      '${vm2Prefix}-vm'
    ]
    balancerName: balancer.outputs.balancerName
    alertEmail: alertEmail
  }
  dependsOn: [
    vm1
    vm2
  ]
}

output logAnalyticsWorkspace string = observability.outputs.workspaceName
output keyVaultName string = keyVault.outputs.vaultName
output keyVaultUri string = keyVault.outputs.vaultUri
output apiHost string = balancer.outputs.publicIpFqdn
output publicIpId string = balancer.outputs.publicIpId
output vmNames object = {
  data: '${vm1Prefix}-vm'
  app: '${vm2Prefix}-vm'
}
