targetScope = 'resourceGroup'

// Key Vault del modo «dos VMs» (spec 024, fase 2; cierra la mitad de H5). Guarda los
// secretos de la API de staging y producción; las VMs los leen con su identidad
// administrada (IMDS -> token -> REST), nunca con una llave ni un secreto.
//
//  - SKU Standard, autorización RBAC (sin políticas de acceso heredadas).
//  - Borrado suave y protección contra purga: un secreto borrado se puede recuperar
//    y nadie puede purgarlo antes del plazo (la protección contra purga NO se puede
//    desactivar una vez activa).
//  - Red: acción por omisión Deny; solo la subred de las VMs (service endpoint
//    Microsoft.KeyVault) y la IP de administración. Sin bypass para servicios de Azure.
//  - Roles: cada VM recibe SOLO «Key Vault Secrets User» sobre este vault. El rol de
//    escritura (Secrets Officer) solo existe para la persona administradora (opcional)
//    y, mientras keyVaultImportWindow sea true, para VM1 (importación de los .env con
//    deploy/kv-import.sh sin sacar los secretos de VM1); se vuelve a desplegar con
//    false para retirarlo.

param name string
param location string
param tags object
@description('Id de la subred de las VMs (con service endpoint Microsoft.KeyVault).')
param subnetId string
@description('IP o CIDR de administración permitidos por el firewall del vault (una IP sin /32; vacío = ninguno).')
param adminIps array = []
@description('principalId de la identidad administrada de VM1 (datos).')
param vm1PrincipalId string
@description('principalId de la identidad administrada de VM2 (app).')
param vm2PrincipalId string
@description('Objeto de Entra ID de la persona que administra los secretos (Secrets Officer). Vacío = no se asigna; se concede a mano.')
param adminObjectId string = ''
@description('true solo durante la importación: VM1 también recibe Secrets Officer. Volver a desplegar con false al terminar.')
param importWindow bool = false
@description('Días de retención del borrado suave (7 a 90).')
@minValue(7)
@maxValue(90)
param softDeleteDays int = 90

@description('Id del workspace de Log Analytics que recibe la auditoría del vault (AuditEvent). Vacío = sin diagnóstico (lo conecta la fase 3).')
param logAnalyticsWorkspaceId string = ''

// Roles integrados (identificadores fijos de Azure).
var secretsUserRole = '4633458b-17de-408a-b874-0445c86b69e6'
var secretsOfficerRole = 'b86a8fe4-44ce-4948-aee5-eccb2c155cd7'

resource vault 'Microsoft.KeyVault/vaults@2023-07-01' = {
  name: name
  location: location
  tags: tags
  properties: {
    tenantId: subscription().tenantId
    sku: {
      family: 'A'
      name: 'standard'
    }
    enableRbacAuthorization: true
    enableSoftDelete: true
    softDeleteRetentionInDays: softDeleteDays
    enablePurgeProtection: true
    enabledForDeployment: false
    enabledForDiskEncryption: false
    enabledForTemplateDeployment: false
    publicNetworkAccess: 'Enabled'
    networkAcls: {
      defaultAction: 'Deny'
      bypass: 'None'
      virtualNetworkRules: [
        {
          id: subnetId
          ignoreMissingVnetServiceEndpoint: false
        }
      ]
      ipRules: [
        for ip in adminIps: {
          value: ip
        }
      ]
    }
  }
}

resource vm1Reader 'Microsoft.Authorization/roleAssignments@2022-04-01' = {
  name: guid(vault.id, vm1PrincipalId, secretsUserRole)
  scope: vault
  properties: {
    roleDefinitionId: subscriptionResourceId('Microsoft.Authorization/roleDefinitions', secretsUserRole)
    principalId: vm1PrincipalId
    principalType: 'ServicePrincipal'
  }
}

resource vm2Reader 'Microsoft.Authorization/roleAssignments@2022-04-01' = {
  name: guid(vault.id, vm2PrincipalId, secretsUserRole)
  scope: vault
  properties: {
    roleDefinitionId: subscriptionResourceId('Microsoft.Authorization/roleDefinitions', secretsUserRole)
    principalId: vm2PrincipalId
    principalType: 'ServicePrincipal'
  }
}

// Ventana de importación: VM1 puede escribir secretos. Temporal y declarativa.
resource vm1ImportWriter 'Microsoft.Authorization/roleAssignments@2022-04-01' = if (importWindow) {
  name: guid(vault.id, vm1PrincipalId, secretsOfficerRole)
  scope: vault
  properties: {
    roleDefinitionId: subscriptionResourceId('Microsoft.Authorization/roleDefinitions', secretsOfficerRole)
    principalId: vm1PrincipalId
    principalType: 'ServicePrincipal'
  }
}

resource adminWriter 'Microsoft.Authorization/roleAssignments@2022-04-01' = if (!empty(adminObjectId)) {
  name: guid(vault.id, adminObjectId, secretsOfficerRole)
  scope: vault
  properties: {
    roleDefinitionId: subscriptionResourceId('Microsoft.Authorization/roleDefinitions', secretsOfficerRole)
    principalId: adminObjectId
    principalType: 'User'
  }
}

// Auditoría del vault (quién leyó o cambió qué secreto) hacia Log Analytics.
// PSRule Azure.KeyVault.Logs. Solo la categoría de auditoría: dentro de la capa gratuita.
resource auditToWorkspace 'Microsoft.Insights/diagnosticSettings@2021-05-01-preview' = if (!empty(logAnalyticsWorkspaceId)) {
  name: 'audit-to-log-analytics'
  scope: vault
  properties: {
    workspaceId: logAnalyticsWorkspaceId
    logs: [
      {
        categoryGroup: 'audit'
        enabled: true
      }
    ]
  }
}

output vaultName string = vault.name
output vaultUri string = vault.properties.vaultUri
output vaultId string = vault.id
