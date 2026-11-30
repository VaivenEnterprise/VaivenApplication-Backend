targetScope = 'subscription'

// Microsoft Defender for Cloud en su plan GRATUITO (spec 024, fase 3). Foundational CSPM
// («CloudPosture» en Free) da recomendaciones y la puntuación de seguridad sin costo; los
// planes de pago de Defender se fijan explícitamente en Free para que nadie los active por
// accidente desde este código. Ámbito de suscripción:
//   az deployment sub what-if -l westus2 -f infra/security-free.bicep
//   az deployment sub create  -l westus2 -f infra/security-free.bicep
// Nota: «CloudPosture» en Standard sería Defender CSPM (de pago); aquí nunca se usa.

@description('Planes de Defender for Cloud que se dejan (o se vuelven) gratuitos.')
param freePlans array = [
  'CloudPosture'
  'VirtualMachines'
  'StorageAccounts'
  'KeyVaults'
  'Arm'
  'Dns'
  'Containers'
  'AppServices'
]

// Secuencial: Azure rechaza cambios concurrentes de precios en la misma suscripción.
@batchSize(1)
resource plans 'Microsoft.Security/pricings@2024-01-01' = [for plan in freePlans: {
  name: plan
  properties: {
    pricingTier: 'Free'
  }
}]

output freePlanNames array = freePlans
