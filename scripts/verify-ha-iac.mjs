// Verificador estático del modo «dos VMs + balanceador público» (infra/ha.bicep).
// Trabaja solo sobre el ARM compilado y los parámetros compilados: no llama a Azure.
//
//   bicep build infra/ha.bicep --outfile ha.json
//   VAIVEN_DNS_LABEL=x VAIVEN_ADMIN_CIDR=203.0.113.7/32 VAIVEN_SSH_PUBLIC_KEY='ssh-ed25519 AAAAC3NzaC1lZDI1NTE5...' \
//     bicep build-params infra/params/ha.bicepparam --outfile ha-params.json
//   node scripts/verify-ha-iac.mjs ha.json ha-params.json
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

const asList = resources => (Array.isArray(resources) ? resources : Object.values(resources));
const byType = (template, type) => asList(template.resources).filter(r => r.type === type);
const nested = deployment => deployment.properties.template;

function validate(arm, params) {
  // Solo siete módulos: red, balanceador, dos NIC y dos VMs. Ningún recurso suelto.
  const top = asList(arm.resources);
  assert.equal(top.length, 6, 'ha.bicep solo declara seis módulos');
  for (const module of top) {
    assert.equal(module.type, 'Microsoft.Resources/deployments');
    assert.equal(module.properties.mode, 'Incremental');
    assert.equal(module.condition, undefined, 'los módulos no son condicionales');
  }
  const [network, balancer, nic1, nic2, vm1, vm2] = top;

  // Defecto cerrado: un CIDR de administración abierto no abre SSH.
  assert.match(arm.variables.safeAdminCidr, /if\(variables\('adminCidrSafe'\), parameters\('adminSourceCidr'\), parameters\('subnetCidr'\)\)/);
  assert.match(arm.variables.adminCidrSafe, /startsWith\(parameters\('adminSourceCidr'\), '0\.'\)/);
  assert.match(arm.variables.adminCidrSafe, /greaterOrEquals\(int\(variables\('adminCidrParts'\)\[1\]\), 24\)/);
  assert.equal(network.properties.parameters.adminSourceCidr.value, "[variables('safeAdminCidr')]");

  // Parámetros: nada abierto, nada secreto.
  const p = params.parameters;
  assert.ok(p.adminSourceCidr.value.includes('/'), 'adminSourceCidr debe ser un CIDR');
  assert.ok(!p.adminSourceCidr.value.startsWith('0.') && p.adminSourceCidr.value !== '*', 'SSH abierto a internet');
  assert.ok(Number(p.adminSourceCidr.value.split('/')[1]) >= 24, 'adminSourceCidr demasiado amplio');
  assert.match(p.sshPublicKey.value, /^(ssh-ed25519|ssh-rsa) /);
  assert.ok(!/PRIVATE KEY/.test(JSON.stringify(params)), 'una llave privada en los parámetros');
  assert.equal(arm.parameters.vm1Size.defaultValue, 'Standard_B2pls_v2');
  assert.equal(arm.parameters.vm2Size.defaultValue, 'Standard_B2pts_v2');
  assert.equal(arm.parameters.imageSku.defaultValue, 'server-arm64');
  assert.equal(arm.parameters.securityType.defaultValue, 'Standard');
  assert.equal(p.vm1Size.value, 'Standard_B2pls_v2');
  assert.equal(p.vm2Size.value, 'Standard_B2pts_v2');
  assert.equal(p.imageSku.value, 'server-arm64');
  assert.equal(p.securityType.value, 'Standard');
  assert.equal(arm.parameters.osDiskSizeGb.defaultValue, 32);
  assert.deepEqual(arm.parameters.apiPorts.defaultValue, [443, 8443]);
  assert.deepEqual(arm.parameters.dataPorts.defaultValue, [27017, 27117, 6379, 6479]);

  // NSG: bases solo desde VM2, SSH solo desde la administración y la subred.
  const nsgRes = byType(nested(network), 'Microsoft.Network/networkSecurityGroups');
  assert.equal(nsgRes.length, 1);
  const rules = Object.fromEntries(nsgRes[0].properties.securityRules.map(r => [r.name, r.properties]));
  assert.equal(rules['data-from-vm2'].sourceAddressPrefix, "[parameters('vm2PrivateIp')]");
  assert.equal(rules['data-from-vm2'].destinationAddressPrefix, "[parameters('vm1PrivateIp')]");
  assert.equal(rules['data-from-vm2'].destinationPortRanges, "[variables('dataPortStrings')]");
  assert.equal(rules['deny-data-from-others'].access, 'Deny');
  assert.ok(rules['deny-data-from-others'].priority > rules['data-from-vm2'].priority, 'el Deny de las bases va después del Allow de VM2');
  assert.ok(rules['deny-data-from-others'].priority < 65000, 'el Deny de las bases debe ir antes de AllowVnetInBound');
  assert.deepEqual(rules['ssh-admin-and-subnet'].sourceAddressPrefixes, ["[parameters('adminSourceCidr')]", "[parameters('subnetCidr')]"]);
  assert.equal(rules['deny-other-ingress'].access, 'Deny');
  for (const [name, rule] of Object.entries(rules)) {
    if (rule.access !== 'Allow') continue;
    const sources = [rule.sourceAddressPrefix, ...(rule.sourceAddressPrefixes ?? [])];
    assert.ok(!sources.some(s => s === '*' || s === '0.0.0.0/0'), `${name}: origen abierto`);
    const ports = JSON.stringify([rule.destinationPortRange, rule.destinationPortRanges]);
    const touchesData = /27017|27117|6379|6479|dataPortStrings/.test(ports);
    if (touchesData) assert.equal(name, 'data-from-vm2', `${name} abre puertos de bases`);
    if (sources.includes('Internet')) {
      assert.ok(!/\b22\b|dataPortStrings/.test(ports), `${name}: Internet no llega a SSH ni a las bases`);
    }
  }
  assert.equal(rules['acme-http-01'].destinationPortRange, '80');
  assert.equal(rules['acme-http-01'].destinationAddressPrefix, "[parameters('vm1PrivateIp')]");
  assert.ok(!byType(nested(network), 'Microsoft.Network/publicIPAddresses').length, 'la red no crea IP públicas');

  // Balanceador: público, Standard, capa 4, sondeos HTTPS /healthz, NAT y salida.
  const lbTemplate = nested(balancer);
  const lb = byType(lbTemplate, 'Microsoft.Network/loadBalancers')[0];
  const pip = byType(lbTemplate, 'Microsoft.Network/publicIPAddresses')[0];
  assert.equal(lb.sku.name, 'Standard');
  assert.equal(pip.sku.name, 'Standard');
  assert.equal(pip.properties.publicIPAllocationMethod, 'Static');
  assert.ok(pip.properties.dnsSettings.domainNameLabel, 'la IP pública necesita etiqueta DNS');
  assert.equal(asList(lbTemplate.resources).length, 2, 'solo balanceador e IP pública');
  const lbp = lb.properties;
  assert.equal(lbp.frontendIPConfigurations.length, 1);
  assert.ok(lbp.frontendIPConfigurations[0].properties.publicIPAddress.id);
  assert.equal(lbp.frontendIPConfigurations[0].properties.subnet, undefined, 'el frontend es público');
  assert.deepEqual(lbp.backendAddressPools, [{ name: 'api' }], 'grupo por NIC, sin direcciones en línea');
  const loops = Object.fromEntries(lbp.copy.map(c => [c.name, c.input.properties]));
  assert.equal(loops.probes.protocol, 'Https');
  assert.equal(loops.probes.requestPath, '/healthz');
  assert.equal(loops.loadBalancingRules.protocol, 'Tcp');
  assert.equal(loops.loadBalancingRules.frontendPort, loops.loadBalancingRules.backendPort);
  assert.equal(loops.loadBalancingRules.disableOutboundSnat, true);
  assert.equal(loops.loadBalancingRules.enableFloatingIP, false);
  const nat = Object.fromEntries(lbp.inboundNatRules.map(r => [r.name, r.properties]));
  assert.deepEqual(Object.keys(nat).sort(), ['acme-http-01-vm1', 'ssh-vm1', 'ssh-vm2']);
  assert.equal(nat['acme-http-01-vm1'].frontendPort, 80);
  assert.equal(nat['ssh-vm1'].backendPort, 22);
  assert.equal(nat['ssh-vm2'].backendPort, 22);
  assert.equal(lbp.outboundRules.length, 1, 'las VMs sin IP pública necesitan regla de salida');
  assert.equal(lbp.outboundRules[0].properties.backendAddressPool.id, "[variables('poolId')]");
  assert.deepEqual(lb.properties.loadBalancingRules, undefined, 'las reglas salen del bucle por puerto');
  assert.deepEqual(balancer.properties.parameters.apiPorts.value, "[parameters('apiPorts')]");

  // NIC: IP privada fija, sin IP pública, unida al grupo; el 80 solo a VM1.
  for (const [nic, natOutput] of [[nic1, 'natVm1Ids'], [nic2, 'natVm2Ids']]) {
    const resource = byType(nested(nic), 'Microsoft.Network/networkInterfaces')[0];
    const ip = resource.properties.ipConfigurations[0].properties;
    assert.equal(ip.privateIPAllocationMethod, 'Static');
    assert.equal(ip.publicIPAddress, undefined, 'las NIC no tienen IP pública');
    assert.ok(ip.loadBalancerBackendAddressPools.length === 1);
    assert.equal(resource.properties.enableIPForwarding, false);
    assert.match(JSON.stringify(nic.properties.parameters.natRuleIds), new RegExp(natOutput));
  }
  assert.match(JSON.stringify(nic1.properties.parameters.privateIp), /vm1PrivateIp/);
  assert.match(JSON.stringify(nic2.properties.parameters.privateIp), /vm2PrivateIp/);
  // acme y SSH de VM1 salen de natVm1Ids; VM2 solo recibe su SSH.
  assert.match(JSON.stringify(lbTemplate.outputs.natVm1Ids), /acme-http-01-vm1/);
  assert.ok(!/acme/.test(JSON.stringify(lbTemplate.outputs.natVm2Ids)), 'el 80 no puede ir a VM2');

  // VMs: Ubuntu por llave SSH, sin contraseña, tamaños ARM por VM, disco administrado.
  assert.equal(vm1.properties.parameters.vmSize.value, "[parameters('vm1Size')]");
  assert.equal(vm2.properties.parameters.vmSize.value, "[parameters('vm2Size')]");
  for (const vm of [vm1, vm2]) {
    const resource = byType(nested(vm), 'Microsoft.Compute/virtualMachines')[0];
    const { osProfile, securityProfile, storageProfile } = resource.properties;
    assert.equal(osProfile.linuxConfiguration.disablePasswordAuthentication, true);
    assert.equal(osProfile.adminPassword, undefined);
    // Ampere (B*ps_v2) no admite Trusted Launch: sin securityProfile salvo que se pida.
    assert.match(JSON.stringify(securityProfile), /TrustedLaunch/);
    assert.match(JSON.stringify(securityProfile), /equals\(parameters\('securityType'\), 'TrustedLaunch'\)/);
    assert.equal(storageProfile.imageReference.offer, 'ubuntu-24_04-lts');
    assert.equal(vm.properties.parameters.osDiskSku.value, 'StandardSSD_LRS');
  }

  // Salidas útiles para el runbook.
  assert.ok(arm.outputs.apiHost && arm.outputs.vmNames);
}

const [, , templatePath, paramsPath] = process.argv;
assert.ok(templatePath && paramsPath, 'Indica el ARM compilado de ha.bicep y los parámetros JSON');
const read = path => JSON.parse(readFileSync(path, 'utf8').replace(/^﻿/, ''));
const arm = read(templatePath);
const params = read(paramsPath);
validate(arm, params);

// Contrapruebas sobre copias en memoria.
const mutate = (source, change) => {
  const copy = structuredClone(source);
  change(copy);
  return copy;
};
const rulesOf = a => byType(nested(asList(a.resources)[0]), 'Microsoft.Network/networkSecurityGroups')[0].properties.securityRules;
assert.throws(() => validate(mutate(arm, a => { rulesOf(a).find(r => r.name === 'data-from-vm2').properties.sourceAddressPrefix = '*'; }), params), 'bases abiertas');
assert.throws(() => validate(mutate(arm, a => { rulesOf(a).find(r => r.name === 'ssh-admin-and-subnet').properties.sourceAddressPrefixes = ['*']; }), params), 'SSH abierto');
assert.throws(() => validate(mutate(arm, a => { rulesOf(a).push({ name: 'x', properties: { priority: 300, access: 'Allow', direction: 'Inbound', sourceAddressPrefix: 'Internet', destinationPortRange: '27017' } }); }), params), 'bases desde Internet');
assert.throws(() => validate(mutate(arm, a => { asList(a.resources)[1].properties.template.resources.find(r => r.type.includes('loadBalancers')).sku.name = 'Basic'; }), params), 'SKU Basic');
assert.throws(() => validate(arm, mutate(params, p => { p.parameters.adminSourceCidr.value = '0.0.0.0/0'; })), 'CIDR abierto');
assert.throws(() => validate(arm, mutate(params, p => { p.parameters.adminSourceCidr.value = '10.0.0.0/8'; })), 'CIDR muy amplio');
assert.throws(() => validate(mutate(arm, a => { asList(a.resources)[0].condition = 'x'; }), params), 'módulo condicional');
assert.throws(() => validate(mutate(arm, a => { a.variables.safeAdminCidr = "[parameters('adminSourceCidr')]"; }), params), 'sin fallo cerrado');
console.log('ARM modo dos VMs: seis módulos, LB público Standard, NSG y 8 contrapruebas en verde.');
