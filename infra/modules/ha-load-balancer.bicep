targetScope = 'resourceGroup'

// Balanceador PÚBLICO Standard de capa 4 (TCP) del modo «dos VMs». No termina
// TLS: la API de cada VM lo termina (Art. XIII, sin nginx). Tiene:
//  - reglas TCP por puerto de API (443 producción, 8443 staging) hacia ambas VMs
//  - sondeos HTTPS a /healthz de la API
//  - reglas NAT de entrada: 80 -> VM1 (HTTP-01 de Let's Encrypt) y SSH 2201/2202
//  - regla de salida para que las VMs (sin IP pública) lleguen a internet
// El grupo es por NIC (no por IP): Azure descartó las direcciones en línea de un
// grupo por IP (piloto 2026-11-19) y las reglas de salida exigen grupo por NIC.

param namePrefix string
param location string
param tags object
@description('Etiqueta DNS de la IP pública: <etiqueta>.<region>.cloudapp.azure.com.')
@minLength(3)
@maxLength(63)
param dnsLabel string
@description('Puertos HTTPS de la API: producción y staging.')
param apiPorts array
@description('Puertos SSH externos hacia VM1 y VM2 (reglas NAT).')
param sshNatPorts array = [
  2201
  2202
]

var balancerName = '${namePrefix}-lb'
var balancerId = resourceId('Microsoft.Network/loadBalancers', balancerName)
var frontendId = '${balancerId}/frontendIPConfigurations/public'
var poolId = '${balancerId}/backendAddressPools/api'

resource publicIp 'Microsoft.Network/publicIPAddresses@2024-05-01' = {
  name: '${namePrefix}-pip'
  location: location
  tags: tags
  sku: {
    name: 'Standard'
    tier: 'Regional'
  }
  properties: {
    publicIPAllocationMethod: 'Static'
    publicIPAddressVersion: 'IPv4'
    dnsSettings: {
      domainNameLabel: dnsLabel
    }
  }
}

resource balancer 'Microsoft.Network/loadBalancers@2024-05-01' = {
  name: balancerName
  location: location
  tags: tags
  sku: {
    name: 'Standard'
    tier: 'Regional'
  }
  properties: {
    frontendIPConfigurations: [
      {
        name: 'public'
        properties: {
          publicIPAddress: {
            id: publicIp.id
          }
        }
      }
    ]
    backendAddressPools: [
      {
        name: 'api'
      }
    ]
    probes: [
      for port in apiPorts: {
        name: 'api-https-${port}'
        properties: {
          protocol: 'Https'
          port: port
          requestPath: '/healthz'
          intervalInSeconds: 15
          numberOfProbes: 2
        }
      }
    ]
    loadBalancingRules: [
      for port in apiPorts: {
        name: 'api-tls-${port}'
        properties: {
          protocol: 'Tcp'
          frontendPort: port
          backendPort: port
          frontendIPConfiguration: {
            id: frontendId
          }
          backendAddressPool: {
            id: poolId
          }
          probe: {
            id: '${balancerId}/probes/api-https-${port}'
          }
          enableFloatingIP: false
          enableTcpReset: true
          idleTimeoutInMinutes: 4
          loadDistribution: 'Default'
          disableOutboundSnat: true
        }
      }
    ]
    inboundNatRules: [
      {
        name: 'acme-http-01-vm1'
        properties: {
          protocol: 'Tcp'
          frontendPort: 80
          backendPort: 80
          frontendIPConfiguration: {
            id: frontendId
          }
          enableFloatingIP: false
          enableTcpReset: true
          idleTimeoutInMinutes: 4
        }
      }
      {
        name: 'ssh-vm1'
        properties: {
          protocol: 'Tcp'
          frontendPort: sshNatPorts[0]
          backendPort: 22
          frontendIPConfiguration: {
            id: frontendId
          }
          enableFloatingIP: false
          enableTcpReset: true
          idleTimeoutInMinutes: 4
        }
      }
      {
        name: 'ssh-vm2'
        properties: {
          protocol: 'Tcp'
          frontendPort: sshNatPorts[1]
          backendPort: 22
          frontendIPConfiguration: {
            id: frontendId
          }
          enableFloatingIP: false
          enableTcpReset: true
          idleTimeoutInMinutes: 4
        }
      }
    ]
    outboundRules: [
      {
        name: 'egress'
        properties: {
          protocol: 'All'
          enableTcpReset: true
          idleTimeoutInMinutes: 15
          allocatedOutboundPorts: 1024
          backendAddressPool: {
            id: poolId
          }
          frontendIPConfigurations: [
            {
              id: frontendId
            }
          ]
        }
      }
    ]
  }
}

output poolId string = poolId
output natVm1Ids array = [
  '${balancerId}/inboundNatRules/acme-http-01-vm1'
  '${balancerId}/inboundNatRules/ssh-vm1'
]
output natVm2Ids array = [
  '${balancerId}/inboundNatRules/ssh-vm2'
]
output publicIpFqdn string = publicIp.properties.dnsSettings.fqdn
output publicIpId string = publicIp.id
output balancerName string = balancer.name
