targetScope = 'resourceGroup'

// NIC de una VM del modo «dos VMs»: IP privada fija, sin IP pública, unida al
// grupo del balanceador y a las reglas NAT que le corresponden.

param name string
param location string
param tags object
param subnetId string
param privateIp string
param backendPoolId string
param natRuleIds array

resource nic 'Microsoft.Network/networkInterfaces@2024-05-01' = {
  name: name
  location: location
  tags: tags
  properties: {
    enableIPForwarding: false
    ipConfigurations: [
      {
        name: 'ipconfig1'
        properties: {
          primary: true
          privateIPAllocationMethod: 'Static'
          privateIPAddressVersion: 'IPv4'
          privateIPAddress: privateIp
          subnet: {
            id: subnetId
          }
          loadBalancerBackendAddressPools: [
            {
              id: backendPoolId
            }
          ]
          loadBalancerInboundNatRules: [
            for ruleId in natRuleIds: {
              id: ruleId
            }
          ]
        }
      }
    ]
  }
}

output nicId string = nic.id
