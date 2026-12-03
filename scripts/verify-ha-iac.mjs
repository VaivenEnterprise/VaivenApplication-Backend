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
  // Solo ocho módulos: red, balanceador, dos NIC, dos VMs, Key Vault y observabilidad. Ningún recurso suelto.
  const top = asList(arm.resources);
  assert.equal(top.length, 8, 'ha.bicep solo declara ocho módulos');
  for (const module of top) {
    assert.equal(module.type, 'Microsoft.Resources/deployments');
    assert.equal(module.properties.mode, 'Incremental');
    assert.equal(module.condition, undefined, 'los módulos no son condicionales');
  }
  const [network, balancer, nic1, nic2, vm1, vm2, keyVault, observability] = top;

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

  // Identidad administrada: ambas VMs, asignada por el sistema (spec 024, fase 2).
  for (const vm of [vm1, vm2]) {
    assert.equal(vm.properties.parameters.systemAssignedIdentity.value, true, 'la VM necesita identidad administrada');
    const resource = byType(nested(vm), 'Microsoft.Compute/virtualMachines')[0];
    assert.match(JSON.stringify(resource.identity), /SystemAssigned/);
    assert.ok(!/UserAssigned/.test(JSON.stringify(resource.identity)), 'solo identidad del sistema');
  }

  // La subred ofrece el service endpoint de Key Vault.
  const subnet = byType(nested(network), 'Microsoft.Network/virtualNetworks')[0].properties.subnets[0].properties;
  assert.deepEqual(subnet.serviceEndpoints.map(e => e.service), ['Microsoft.KeyVault']);

  // Key Vault: RBAC, borrado suave, purga protegida, red cerrada, solo lectura para las VMs.
  assert.match(JSON.stringify(keyVault.properties.parameters.vm1PrincipalId), /principalId/);
  assert.match(JSON.stringify(keyVault.properties.parameters.vm2PrincipalId), /principalId/);
  const kvTemplate = nested(keyVault);
  const vault = byType(kvTemplate, 'Microsoft.KeyVault/vaults')[0];
  const vp = vault.properties;
  assert.equal(vp.sku.name, 'standard');
  assert.equal(vp.enableRbacAuthorization, true, 'sin políticas de acceso heredadas');
  assert.equal(vp.enableSoftDelete, true);
  assert.equal(vp.enablePurgeProtection, true);
  assert.equal(vp.networkAcls.defaultAction, 'Deny', 'el vault no debe abrirse a Internet');
  assert.equal(vp.networkAcls.bypass, 'None');
  assert.equal(vp.networkAcls.virtualNetworkRules.length, 1);
  assert.ok(vp.networkAcls.virtualNetworkRules[0].id);
  assert.ok(!/0\.0\.0\.0\/0/.test(JSON.stringify(vp.networkAcls)), 'ipRules abiertas');
  assert.equal(vp.enabledForDeployment, false);
  assert.equal(vp.enabledForTemplateDeployment, false);
  assert.equal(kvTemplate.parameters.softDeleteDays.minValue, 7);
  assert.equal(kvTemplate.parameters.softDeleteDays.maxValue, 90);
  const SECRETS_USER = '4633458b-17de-408a-b874-0445c86b69e6';
  const SECRETS_OFFICER = 'b86a8fe4-44ce-4948-aee5-eccb2c155cd7';
  assert.equal(kvTemplate.variables.secretsUserRole, SECRETS_USER);
  assert.equal(kvTemplate.variables.secretsOfficerRole, SECRETS_OFFICER);
  const assignments = byType(kvTemplate, 'Microsoft.Authorization/roleAssignments');
  assert.equal(assignments.length, 4, 'dos lectores, ventana de importación y administrador');
  const readers = assignments.filter(a => /secretsUserRole/.test(a.properties.roleDefinitionId));
  assert.equal(readers.length, 2, 'cada VM recibe Secrets User');
  for (const a of assignments) {
    assert.match(a.scope ?? '', /vaults/, 'los roles se asignan sobre el vault, no sobre el grupo ni la suscripción');
    if (!readers.includes(a)) {
      assert.match(a.properties.roleDefinitionId, /secretsOfficerRole/);
      assert.ok(a.condition, 'Secrets Officer debe ser condicional');
    }
  }
  assert.equal(kvTemplate.parameters.importWindow.defaultValue, false);
  assert.equal(arm.parameters.keyVaultImportWindow.defaultValue, false, 'la ventana de importación está cerrada por omisión');
  assert.equal(p.keyVaultImportWindow.value, false, 'la ventana de importación debe estar cerrada en los parámetros');

  // Observabilidad de costo cero (spec 024, fase 3): workspace con tope diario dentro de
  // los 5 GB gratuitos, agente en las dos VMs, 4 alertas y un grupo de acción por correo.
  const obs = nested(observability);
  const workspace = byType(obs, 'Microsoft.OperationalInsights/workspaces')[0];
  assert.equal(workspace.properties.sku.name, 'PerGB2018');
  assert.equal(workspace.properties.retentionInDays, "[parameters('retentionDays')]");
  assert.equal(obs.parameters.retentionDays.defaultValue, 30, 'la retención incluida sin costo es de 30 días');
  assert.ok(obs.parameters.retentionDays.maxValue <= 31, 'retención mayor que la gratuita');
  assert.match(JSON.stringify(workspace.properties.workspaceCapping), /dailyQuotaGb/, 'sin tope diario de ingesta');
  const dailyQuota = Number(obs.parameters.dailyQuotaGb.defaultValue);
  assert.ok(dailyQuota > 0 && dailyQuota * 31 < 5, `el tope diario (${dailyQuota} GB) debe dejar el mes bajo 5 GB gratuitos`);
  const dcr = byType(obs, 'Microsoft.Insights/dataCollectionRules')[0];
  assert.equal(dcr.kind, 'Linux');
  const facilities = dcr.properties.dataSources.syslog.flatMap(x => x.facilityNames);
  for (const f of ['auth', 'authpriv', 'local1']) assert.ok(facilities.includes(f), `falta la facility ${f}`);
  assert.equal(dcr.properties.dataFlows.length, 1);
  assert.match(dcr.properties.dataFlows[0].transformKql, /status/, 'la regla debe descartar los request que no son 5xx');
  const extensions = byType(obs, 'Microsoft.Compute/virtualMachines/extensions');
  assert.equal(extensions.length, 1, 'un bucle: una extensión por VM');
  assert.equal(extensions[0].properties.type, 'AzureMonitorLinuxAgent');
  assert.equal(extensions[0].properties.publisher, 'Microsoft.Azure.Monitor');
  assert.equal(byType(obs, 'Microsoft.Insights/dataCollectionRuleAssociations').length, 1);
  assert.match(JSON.stringify(observability.properties.parameters.vmNames), /vm1Prefix.*vm2Prefix/);
  const metricAlerts = byType(obs, 'Microsoft.Insights/metricAlerts');
  const logAlerts = byType(obs, 'Microsoft.Insights/scheduledQueryRules');
  assert.equal(metricAlerts.length, 2, 'dos alertas de métrica (gratis dentro de 10 series)');
  assert.equal(logAlerts.length, 2, 'dos alertas de registros');
  assert.ok(metricAlerts.some(a => a.properties.criteria.allOf[0].metricName === 'DipAvailability'), 'falta la alerta del sondeo del balanceador');
  for (const a of logAlerts) {
    assert.equal(a.properties.evaluationFrequency, 'PT15M', 'una alerta de registros más frecuente cuesta más');
    assert.equal(a.properties.criteria.allOf.length, 1);
  }
  assert.match(logAlerts.map(a => a.properties.criteria.allOf[0].query).join('\n'), /auth\.login_failed[\s\S]*auth\.refresh_reuse|auth\.refresh_reuse[\s\S]*auth\.login_failed/);
  // Spec 027: la alerta de autenticación cuenta también los fallos de MFA y los
  // bloqueos por límite de tasa, con umbrales que sí se alcanzan (el límite de
  // tasa frena antes de 30 fallos).
  const authQuery = logAlerts.map(a => a.properties.criteria.allOf[0].query).find(q => q.includes('auth.login_failed'));
  assert.ok(authQuery, 'falta la alerta de autenticación');
  for (const piece of ['mfa.failed', 'ratelimit.blocked', 'fallidos >= 10', 'bloqueos >= 5', 'reutilizados >= 1']) {
    assert.ok(authQuery.includes(piece), `la alerta de autenticación debe incluir «${piece}»`);
  }
  // Spec 027 (RF-04 y RF-05): la lentitud va en la misma regla de 5xx (una
  // tercera regla de registros costaría) y el workbook RED es gratuito.
  const errQuery = logAlerts.map(a => a.properties.criteria.allOf[0].query).find(q => q.includes('errores >= 10'));
  assert.ok(errQuery && errQuery.includes('lentas >= 10') && errQuery.includes('toint(r.status) >= 500'), 'la regla de 5xx debe incluir la condición de lentitud y comparar el estado como número');
  // La DCR debe conservar 5xx, lentas y la muestra (el `has "status":5` anterior
  // no coincidía con «503» y descartaba también los 5xx).
  const dcrKql = JSON.stringify(obs.resources ?? []);
  for (const piece of ['codigo >= 500', 'ms >= 1500', 'fin == \\"0\\"']) {
    assert.ok(dcrKql.includes(piece), `la transformación de la DCR debe incluir «${piece}»`);
  }
  const workbooks = byType(obs, 'Microsoft.Insights/workbooks');
  assert.equal(workbooks.length, 1, 'un workbook de métricas RED');
  // En el ARM compilado serializedData es string(variables('workbookContent')).
  assert.match(String(workbooks[0].properties.serializedData), /workbookContent/);
  const wbData = JSON.stringify(obs.variables?.workbookContent ?? {});
  for (const piece of ['red-por-ruta', 'red-en-el-tiempo', 'trazas-con-error', 'percentile(ms_muestra, 95)', 'trace_span']) {
    assert.ok(wbData.includes(piece), `el workbook debe incluir «${piece}»`);
  }
  const actionGroup = byType(obs, 'Microsoft.Insights/actionGroups')[0];
  assert.deepEqual(Object.keys(actionGroup.properties).filter(k => /sms|voice|webhook|azureApp|itsm|logicApp/i.test(k)), [], 'solo correo (los demás canales cuestan)');

  // Salidas útiles para el runbook.
  assert.ok(arm.outputs.apiHost && arm.outputs.vmNames && arm.outputs.keyVaultName && arm.outputs.keyVaultUri);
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
const vaultOf = a => byType(nested(asList(a.resources)[6]), 'Microsoft.KeyVault/vaults')[0];
assert.throws(() => validate(mutate(arm, a => { vaultOf(a).properties.networkAcls.defaultAction = 'Allow'; }), params), 'vault abierto');
assert.throws(() => validate(mutate(arm, a => { vaultOf(a).properties.enablePurgeProtection = false; }), params), 'sin protección contra purga');
assert.throws(() => validate(mutate(arm, a => { vaultOf(a).properties.enableRbacAuthorization = false; }), params), 'sin RBAC');
assert.throws(() => validate(mutate(arm, a => {
  for (const x of byType(nested(asList(a.resources)[6]), 'Microsoft.Authorization/roleAssignments')) {
    x.properties.roleDefinitionId = "[subscriptionResourceId('Microsoft.Authorization/roleDefinitions', variables('secretsOfficerRole'))]";
  }
}), params), 'lectores con rol de escritura');
assert.throws(() => validate(mutate(arm, a => { delete byType(nested(asList(a.resources)[4]), 'Microsoft.Compute/virtualMachines')[0].identity; }), params), 'VM sin identidad');
assert.throws(() => validate(arm, mutate(params, p => { p.parameters.keyVaultImportWindow.value = true; })), 'ventana de importación abierta');
const obsOf = a => nested(asList(a.resources)[7]);
assert.throws(() => validate(mutate(arm, a => { obsOf(a).parameters.dailyQuotaGb.defaultValue = '0.5'; }), params), 'tope diario sobre la cuota gratuita');
assert.throws(() => validate(mutate(arm, a => { delete byType(obsOf(a), 'Microsoft.OperationalInsights/workspaces')[0].properties.workspaceCapping; }), params), 'sin tope diario');
assert.throws(() => validate(mutate(arm, a => { byType(obsOf(a), 'Microsoft.Insights/scheduledQueryRules')[0].properties.evaluationFrequency = 'PT1M'; }), params), 'alerta de registros cada minuto');
assert.throws(() => validate(mutate(arm, a => { byType(obsOf(a), 'Microsoft.OperationalInsights/workspaces')[0].properties.sku.name = 'CapacityReservation'; }), params), 'SKU de reserva de capacidad');
assert.throws(() => validate(mutate(arm, a => { a.variables.safeAdminCidr = "[parameters('adminSourceCidr')]"; }), params), 'sin fallo cerrado');
console.log('ARM modo dos VMs: ocho módulos, LB público Standard, NSG, Key Vault cerrado, observabilidad de costo cero y 18 contrapruebas en verde.');
