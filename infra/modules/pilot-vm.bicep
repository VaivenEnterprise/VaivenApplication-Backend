targetScope = 'resourceGroup'

param namePrefix string
param location string
param tags object
param nicId string
param vmSize string
param osDiskSizeGb int
param osDiskSku 'Standard_LRS' | 'StandardSSD_LRS'
param imageSku string
param imageVersion string
param adminUsername string
param sshPublicKey string

@description('TrustedLaunch por defecto. Las SKU Ampere B*ps_v2 no lo admiten (TrustedLaunchDisabled): ahí se usa Standard (sin securityProfile).')
param securityType 'TrustedLaunch' | 'Standard' = 'TrustedLaunch'

@description('Identidad administrada asignada por el sistema (spec 024: lectura de Key Vault). Apagada por omisión: el piloto no cambia.')
param systemAssignedIdentity bool = false

// El disco administrado se crea de la imagen aprobada y se elimina junto con la VM
// solo cuando se apruebe la operación de limpieza. No se clonan discos existentes.
resource pilotVm 'Microsoft.Compute/virtualMachines@2024-03-01' = {
  name: '${namePrefix}-vm'
  location: location
  tags: tags
  identity: systemAssignedIdentity ? {
    type: 'SystemAssigned'
  } : null
  properties: {
    hardwareProfile: {
      vmSize: vmSize
    }
    storageProfile: {
      imageReference: {
        publisher: 'Canonical'
        offer: 'ubuntu-24_04-lts'
        sku: imageSku
        version: imageVersion
      }
      osDisk: {
        name: '${namePrefix}-os'
        createOption: 'FromImage'
        deleteOption: 'Delete'
        diskSizeGB: osDiskSizeGb
        managedDisk: {
          storageAccountType: osDiskSku
        }
      }
    }
    osProfile: {
      computerName: '${namePrefix}-vm'
      adminUsername: adminUsername
      linuxConfiguration: {
        disablePasswordAuthentication: true
        ssh: {
          publicKeys: [
            {
              path: '/home/${adminUsername}/.ssh/authorized_keys'
              keyData: sshPublicKey
            }
          ]
        }
      }
    }
    networkProfile: {
      networkInterfaces: [
        {
          id: nicId
          properties: {
            primary: true
            deleteOption: 'Delete'
          }
        }
      ]
    }
    securityProfile: securityType == 'TrustedLaunch' ? {
      securityType: 'TrustedLaunch'
      uefiSettings: {
        secureBootEnabled: true
        vTpmEnabled: true
      }
    } : null
  }
}

output principalId string = systemAssignedIdentity ? pilotVm.identity.principalId : ''
