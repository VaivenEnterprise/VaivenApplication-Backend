targetScope = 'resourceGroup'

// Red del modo «dos VMs» (docs/migracion-cuenta-nueva.md): VNet, una subred y su
// NSG. MongoDB y Redis solo se alcanzan desde la IP privada de VM2; nada de
// ellos es público. SSH solo desde la IP de administración (nunca 0.0.0.0/0).

param namePrefix string
param location string
param tags object
param vnetCidr string
param subnetCidr string
param vm1PrivateIp string
param vm2PrivateIp string
@description('Puertos HTTPS de la API publicados por el balanceador (producción y staging).')
param apiPorts array
@description('Puertos de MongoDB y Redis de VM1 (staging y producción) que solo VM2 puede alcanzar.')
param dataPorts array
@description('CIDR de administración (una IP /32 de preferencia). Origen único de SSH.')
param adminSourceCidr string

var dataPortStrings = [for port in dataPorts: string(port)]
var apiPortStrings = [for port in apiPorts: string(port)]

resource nsg 'Microsoft.Network/networkSecurityGroups@2024-05-01' = {
  name: '${namePrefix}-nsg'
  location: location
  tags: tags
  properties: {
    securityRules: [
      {
        // El balanceador Standard exige permitir explícitamente el tráfico entrante.
        name: 'api-https-public'
        properties: {
          priority: 100
          direction: 'Inbound'
          access: 'Allow'
          protocol: 'Tcp'
          sourceAddressPrefix: 'Internet'
          sourcePortRange: '*'
          destinationAddressPrefix: '*'
          destinationPortRanges: apiPortStrings
        }
      }
      {
        // Sondeos de salud del balanceador (168.63.129.16).
        name: 'lb-health-probe'
        properties: {
          priority: 110
          direction: 'Inbound'
          access: 'Allow'
          protocol: 'Tcp'
          sourceAddressPrefix: 'AzureLoadBalancer'
          sourcePortRange: '*'
          destinationAddressPrefix: '*'
          destinationPortRanges: apiPortStrings
        }
      }
      {
        // Desafío HTTP-01 de Let's Encrypt: la regla NAT del balanceador lo envía
        // solo a VM1. Certbot escucha en el 80 únicamente al emitir o renovar.
        name: 'acme-http-01'
        properties: {
          priority: 120
          direction: 'Inbound'
          access: 'Allow'
          protocol: 'Tcp'
          sourceAddressPrefix: 'Internet'
          sourcePortRange: '*'
          destinationAddressPrefix: vm1PrivateIp
          destinationPortRange: '80'
        }
      }
      {
        // SSH de administración (por las reglas NAT 2201/2202 del balanceador) y
        // sincronización VM1 -> VM2 dentro de la subred.
        name: 'ssh-admin-and-subnet'
        properties: {
          priority: 130
          direction: 'Inbound'
          access: 'Allow'
          protocol: 'Tcp'
          sourceAddressPrefixes: [
            adminSourceCidr
            subnetCidr
          ]
          sourcePortRange: '*'
          destinationAddressPrefix: '*'
          destinationPortRange: '22'
        }
      }
      {
        name: 'data-from-vm2'
        properties: {
          priority: 140
          direction: 'Inbound'
          access: 'Allow'
          protocol: 'Tcp'
          sourceAddressPrefix: vm2PrivateIp
          sourcePortRange: '*'
          destinationAddressPrefix: vm1PrivateIp
          destinationPortRanges: dataPortStrings
        }
      }
      {
        // La regla predeterminada AllowVnetInBound permitiría a cualquier recurso
        // de la VNet llegar a las bases: se cierra antes que ella.
        name: 'deny-data-from-others'
        properties: {
          priority: 200
          direction: 'Inbound'
          access: 'Deny'
          protocol: '*'
          sourceAddressPrefix: '*'
          sourcePortRange: '*'
          destinationAddressPrefix: '*'
          destinationPortRanges: dataPortStrings
        }
      }
      {
        name: 'deny-other-ingress'
        properties: {
          priority: 4096
          direction: 'Inbound'
          access: 'Deny'
          protocol: '*'
          sourceAddressPrefix: '*'
          sourcePortRange: '*'
          destinationAddressPrefix: '*'
          destinationPortRange: '*'
        }
      }
    ]
  }
}

resource vnet 'Microsoft.Network/virtualNetworks@2024-05-01' = {
  name: '${namePrefix}-vnet'
  location: location
  tags: tags
  properties: {
    addressSpace: {
      addressPrefixes: [
        vnetCidr
      ]
    }
    subnets: [
      {
        name: 'vms'
        properties: {
          addressPrefix: subnetCidr
          networkSecurityGroup: {
            id: nsg.id
          }
          // Spec 024 (fase 2): el Key Vault solo acepta la subred de las VMs por esta vía.
          serviceEndpoints: [
            {
              service: 'Microsoft.KeyVault'
              locations: [
                location
              ]
            }
          ]
        }
      }
    ]
  }
}

output subnetId string = '${vnet.id}/subnets/vms'
output vnetId string = vnet.id
output nsgId string = nsg.id
