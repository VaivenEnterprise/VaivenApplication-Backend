targetScope = 'resourceGroup'

// Observabilidad de costo cero del modo «dos VMs» (spec 024, fase 3; plan bancario
// fase C): un workspace de Log Analytics dentro de la capa gratuita, el Azure Monitor
// Agent en las dos VMs con una regla de recolección (syslog y logs JSON de la API) y
// cuatro alertas básicas. Costo estimado en specs/024-datos-y-secretos-seguros/plan.md §3.
//
//  - Workspace PerGB2018, retención de 30 días y TOPE DIARIO de 0,15 GB (≈ 4,6 GB al mes):
//    la ingesta nunca pasa de los 5 GB gratuitos; al llegar al tope se detiene la
//    ingesta hasta el día siguiente (no se cobra).
//  - Logs de la API: el contenedor escribe por el driver syslog de Docker (facility
//    local1, etiqueta vaiven-api; deploy/docker-compose.yml) y el agente los lee con la
//    fuente syslog. La regla descarta en el origen las líneas «request» que no son 5xx
//    para no gastar la cuota. Los logs no llevan datos personales (Art. VI.5).
//  - Alertas: 2 de métrica (gratis dentro de 10 series) y 2 de búsqueda en registros
//    cada 15 minutos (≈ USD 0,5 al mes cada una). Notifican a un grupo de acción por
//    correo (gratis dentro de 1 000 correos al mes).
//  - El agente usa la identidad administrada de cada VM (la crea ha.bicep).

param namePrefix string
param location string
param tags object
@description('Nombres de las VMs que reciben el agente y la regla de recolección.')
param vmNames array
@description('Nombre del balanceador público (sondeo de salud de la API).')
param balancerName string
@description('Correo que recibe las alertas. Vacío = el grupo de acción se crea sin destinatario (las alertas quedan visibles en el portal).')
param alertEmail string = ''
@description('Retención en días (30 es lo incluido sin costo).')
@minValue(30)
@maxValue(31)
param retentionDays int = 30
@description('Tope diario de ingesta en GB, como texto decimal (0.15 GB x 31 días < 5 GB gratuitos al mes).')
param dailyQuotaGb string = '0.15'

var workspaceName = '${namePrefix}-logs'
var apiProcessFilter = 'vaiven-api'

resource workspace 'Microsoft.OperationalInsights/workspaces@2023-09-01' = {
  name: workspaceName
  location: location
  tags: tags
  properties: {
    sku: {
      name: 'PerGB2018'
    }
    retentionInDays: retentionDays
    workspaceCapping: {
      dailyQuotaGb: json(dailyQuotaGb)
    }
    publicNetworkAccessForIngestion: 'Enabled'
    publicNetworkAccessForQuery: 'Enabled'
    features: {
      enableLogAccessUsingOnlyResourcePermissions: true
    }
  }
}

resource collectionRule 'Microsoft.Insights/dataCollectionRules@2023-03-11' = {
  name: '${namePrefix}-dcr-linux'
  location: location
  tags: tags
  kind: 'Linux'
  properties: {
    dataSources: {
      syslog: [
        {
          // Accesos y elevaciones de privilegio (ssh, sudo): informativo.
          name: 'auth'
          streams: [
            'Microsoft-Syslog'
          ]
          facilityNames: [
            'auth'
            'authpriv'
          ]
          logLevels: [
            'Info'
            'Notice'
            'Warning'
            'Error'
            'Critical'
            'Alert'
            'Emergency'
          ]
        }
        {
          // Sistema: solo avisos y peores (Docker, kernel, servicios).
          name: 'system'
          streams: [
            'Microsoft-Syslog'
          ]
          facilityNames: [
            'daemon'
            'kern'
            'syslog'
          ]
          logLevels: [
            'Warning'
            'Error'
            'Critical'
            'Alert'
            'Emergency'
          ]
        }
        {
          // API de VAIVÉN: el driver syslog de Docker usa local1 (JSON por línea).
          name: 'vaivenApi'
          streams: [
            'Microsoft-Syslog'
          ]
          facilityNames: [
            'local1'
          ]
          logLevels: [
            'Info'
            'Notice'
            'Warning'
            'Error'
            'Critical'
            'Alert'
            'Emergency'
          ]
        }
      ]
    }
    destinations: {
      logAnalytics: [
        {
          name: 'workspace'
          workspaceResourceId: workspace.id
        }
      ]
    }
    dataFlows: [
      {
        streams: [
          'Microsoft-Syslog'
        ]
        destinations: [
          'workspace'
        ]
        outputStream: 'Microsoft-Syslog'
        // Cuota: de la API solo se guardan avisos, errores, eventos de seguridad y los
        // «request» con estado 5xx; los «request» normales se descartan en el agente.
        transformKql: 'source | where (ProcessName !startswith "${apiProcessFilter}") or (SyslogMessage !has "\\"msg\\":\\"request\\"") or (SyslogMessage has "\\"status\\":5")'
      }
    ]
  }
}

resource vms 'Microsoft.Compute/virtualMachines@2024-03-01' existing = [for name in vmNames: {
  name: name
}]

// Azure Monitor Agent con la identidad del sistema de cada VM.
resource agents 'Microsoft.Compute/virtualMachines/extensions@2024-03-01' = [for (name, i) in vmNames: {
  parent: vms[i]
  name: 'AzureMonitorLinuxAgent'
  location: location
  tags: tags
  properties: {
    publisher: 'Microsoft.Azure.Monitor'
    type: 'AzureMonitorLinuxAgent'
    typeHandlerVersion: '1.0'
    autoUpgradeMinorVersion: true
    enableAutomaticUpgrade: true
  }
}]

resource associations 'Microsoft.Insights/dataCollectionRuleAssociations@2022-06-01' = [for (name, i) in vmNames: {
  name: '${namePrefix}-dcr-association'
  scope: vms[i]
  properties: {
    dataCollectionRuleId: collectionRule.id
    description: 'Syslog y logs de la API de VAIVÉN (spec 024, fase 3)'
  }
  dependsOn: [
    agents
  ]
}]

resource actionGroup 'Microsoft.Insights/actionGroups@2023-01-01' = {
  name: '${namePrefix}-alerts'
  location: 'Global'
  tags: tags
  properties: {
    groupShortName: take(namePrefix, 12)
    enabled: true
    emailReceivers: empty(alertEmail) ? [] : [
      {
        name: 'responsable'
        emailAddress: alertEmail
        useCommonAlertSchema: true
      }
    ]
  }
}

resource balancer 'Microsoft.Network/loadBalancers@2024-05-01' existing = {
  name: balancerName
}

// 1. API caída: el sondeo HTTPS del balanceador deja de dar 100 % por cada VM y puerto.
resource apiDown 'Microsoft.Insights/metricAlerts@2018-03-01' = {
  name: '${namePrefix}-alert-api-caida'
  location: 'global'
  tags: tags
  properties: {
    description: 'El sondeo de salud del balanceador marca una VM de la API como no disponible (HTTPS /healthz).'
    severity: 1
    enabled: true
    scopes: [
      balancer.id
    ]
    evaluationFrequency: 'PT1M'
    windowSize: 'PT5M'
    criteria: {
      'odata.type': 'Microsoft.Azure.Monitor.SingleResourceMultipleMetricCriteria'
      allOf: [
        {
          name: 'sondeo'
          criterionType: 'StaticThresholdCriterion'
          metricName: 'DipAvailability'
          metricNamespace: 'Microsoft.Network/loadBalancers'
          operator: 'LessThan'
          threshold: 100
          timeAggregation: 'Average'
          dimensions: [
            {
              name: 'BackendIPAddress'
              operator: 'Include'
              values: [
                '*'
              ]
            }
            {
              name: 'BackendPort'
              operator: 'Include'
              values: [
                '*'
              ]
            }
          ]
        }
      ]
    }
    actions: [
      {
        actionGroupId: actionGroup.id
      }
    ]
  }
}

// 2. VM no disponible (plataforma).
resource vmDown 'Microsoft.Insights/metricAlerts@2018-03-01' = {
  name: '${namePrefix}-alert-vm-no-disponible'
  location: 'global'
  tags: tags
  properties: {
    description: 'Una VM de VAIVÉN dejó de estar disponible según la plataforma.'
    severity: 1
    enabled: true
    scopes: [for (name, i) in vmNames: vms[i].id]
    targetResourceType: 'Microsoft.Compute/virtualMachines'
    targetResourceRegion: location
    evaluationFrequency: 'PT1M'
    windowSize: 'PT5M'
    criteria: {
      'odata.type': 'Microsoft.Azure.Monitor.MultipleResourceMultipleMetricCriteria'
      allOf: [
        {
          name: 'disponibilidad'
          criterionType: 'StaticThresholdCriterion'
          metricName: 'VmAvailabilityMetric'
          metricNamespace: 'Microsoft.Compute/virtualMachines'
          operator: 'LessThan'
          threshold: 1
          timeAggregation: 'Average'
        }
      ]
    }
    actions: [
      {
        actionGroupId: actionGroup.id
      }
    ]
  }
}

// 3. Respuestas 5xx elevadas (de la API, en el syslog local1).
resource errors5xx 'Microsoft.Insights/scheduledQueryRules@2022-06-15' = {
  name: '${namePrefix}-alert-5xx'
  location: location
  tags: tags
  properties: {
    displayName: 'VAIVEN: respuestas 5xx elevadas'
    description: 'Diez o más respuestas 5xx de la API en 15 minutos.'
    severity: 2
    enabled: true
    scopes: [
      workspace.id
    ]
    evaluationFrequency: 'PT15M'
    windowSize: 'PT15M'
    criteria: {
      allOf: [
        {
          query: 'Syslog | where ProcessName startswith "${apiProcessFilter}" | where SyslogMessage has "\\"msg\\":\\"request\\"" and SyslogMessage has "\\"status\\":5" | summarize errores = count() by Computer | where errores >= 10'
          timeAggregation: 'Count'
          operator: 'GreaterThan'
          threshold: 0
          failingPeriods: {
            numberOfEvaluationPeriods: 1
            minFailingPeriodsToAlert: 1
          }
        }
      ]
    }
    actions: {
      actionGroups: [
        actionGroup.id
      ]
    }
  }
}

// 4. Ráfaga de inicios de sesión fallidos o reutilización de un refresh token.
resource authBurst 'Microsoft.Insights/scheduledQueryRules@2022-06-15' = {
  name: '${namePrefix}-alert-auth'
  location: location
  tags: tags
  properties: {
    displayName: 'VAIVEN: ráfaga de fallos o bloqueos de autenticación, o auth.refresh_reuse'
    description: 'En 15 minutos: 10 o más auth.login_failed + mfa.failed, 5 o más ratelimit.blocked de autenticación, o cualquier auth.refresh_reuse (spec 027: el límite de tasa frena antes de 30 fallos).'
    severity: 2
    enabled: true
    scopes: [
      workspace.id
    ]
    evaluationFrequency: 'PT15M'
    windowSize: 'PT15M'
    criteria: {
      allOf: [
        {
          query: 'Syslog | where ProcessName startswith "${apiProcessFilter}" | where SyslogMessage has "\\"msg\\":\\"security_event\\"" | summarize fallidos = countif(SyslogMessage has "auth.login_failed" or SyslogMessage has "mfa.failed"), bloqueos = countif(SyslogMessage has "ratelimit.blocked" and SyslogMessage contains "\\"category\\":\\"auth"), reutilizados = countif(SyslogMessage has "auth.refresh_reuse") | where fallidos >= 10 or bloqueos >= 5 or reutilizados >= 1'
          timeAggregation: 'Count'
          operator: 'GreaterThan'
          threshold: 0
          failingPeriods: {
            numberOfEvaluationPeriods: 1
            minFailingPeriodsToAlert: 1
          }
        }
      ]
    }
    actions: {
      actionGroups: [
        actionGroup.id
      ]
    }
  }
}

output workspaceName string = workspace.name
output workspaceId string = workspace.id
output actionGroupName string = actionGroup.name
