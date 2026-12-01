// Verificador estático de infra/security-free.bicep (spec 024, fase 3): Defender for Cloud
// solo en el plan GRATUITO. Trabaja sobre el ARM compilado; no llama a Azure.
//
//   bicep build infra/security-free.bicep --outfile security-free.json
//   node scripts/verify-security-free.mjs security-free.json
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

const asList = resources => (Array.isArray(resources) ? resources : Object.values(resources));

function validate(arm) {
  assert.match(arm.$schema, /subscriptionDeploymentTemplate/, 'debe ser un despliegue de suscripción');
  const pricings = asList(arm.resources).filter(r => r.type === 'Microsoft.Security/pricings');
  assert.equal(pricings.length, 1, 'un bucle de planes');
  const plan = pricings[0];
  assert.equal(plan.properties.pricingTier, 'Free', 'ningún plan de Defender de pago');
  assert.equal(plan.properties.subPlan, undefined, 'sin subplanes (son de pago)');
  assert.equal(String(plan.copy.mode).toLowerCase(), 'serial', 'los precios se cambian de uno en uno');
  const names = arm.parameters.freePlans.defaultValue;
  assert.ok(names.includes('CloudPosture'), 'Foundational CSPM (CloudPosture en Free)');
  assert.equal(new Set(names).size, names.length);
  assert.equal(asList(arm.resources).length, 1, 'solo precios de Defender');
}

const [, , templatePath] = process.argv;
assert.ok(templatePath, 'Indica el ARM compilado de security-free.bicep');
const arm = JSON.parse(readFileSync(templatePath, 'utf8').replace(/^﻿/, ''));
validate(arm);

const mutate = (source, change) => {
  const copy = structuredClone(source);
  change(copy);
  return copy;
};
const first = a => asList(a.resources)[0];
assert.throws(() => validate(mutate(arm, a => { first(a).properties.pricingTier = 'Standard'; })), 'plan de pago');
assert.throws(() => validate(mutate(arm, a => { first(a).properties.subPlan = 'P2'; })), 'subplan de pago');
assert.throws(() => validate(mutate(arm, a => { first(a).copy.mode = 'Parallel'; })), 'cambios concurrentes');
assert.throws(() => validate(mutate(arm, a => { a.parameters.freePlans.defaultValue = ['VirtualMachines']; })), 'sin CSPM gratuito');
console.log('Defender for Cloud: solo planes gratuitos y 4 contrapruebas en verde.');
