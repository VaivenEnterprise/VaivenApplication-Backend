// Verificador estático de la cadena de despliegue a producción (spec 018, T032).
// Falla si el workflow despliega sin `cosign verify`, sin `environment: production`
// o por etiqueta, o si el script manual vuelve a poder desplegar.
//   node --test .github/scripts/deploy-production.test.mjs
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';

const read = p => readFileSync(new URL(`../../${p}`, import.meta.url), 'utf8');
const wf = read('.github/workflows/deploy-production.yml');
const runner = read('.github/scripts/vm-run.sh');
const script = read('scripts/deploy-production.sh');
const remote = read('deploy/remote-deploy.sh');

// Texto del job `name:` (hasta el siguiente job de primer nivel).
function job(name) {
  const start = wf.indexOf(`\n  ${name}:\n`);
  assert.ok(start >= 0, `falta el job ${name}`);
  const rest = wf.slice(start + 1);
  const next = rest.slice(1).search(/\n {2}[a-z][a-z-]*:\n/);
  return next < 0 ? rest : rest.slice(0, next + 1);
}
const before = (text, a, b) => {
  const i = text.indexOf(a);
  const j = text.indexOf(b);
  assert.ok(i >= 0, `falta «${a}»`);
  assert.ok(j >= 0, `falta «${b}»`);
  assert.ok(i < j, `«${a}» debe ir antes que «${b}»`);
};

test('solo se dispara a mano y desde main', () => {
  assert.match(wf, /^on:\n {2}workflow_dispatch:/m);
  assert.doesNotMatch(wf, /^ {2}(push|pull_request|pull_request_target|workflow_run|schedule):/m);
  assert.match(wf, /\[ "\$REF" = refs\/heads\/main \]/);
});

test('el commit debe estar en main y tener CI en verde', () => {
  assert.match(wf, /compare\/main\.\.\.\$sha/);
  assert.match(wf, /behind\|identical/);
  assert.match(wf, /workflows\/ci\.yml\/runs\?head_sha=\$sha&event=push&status=success/);
});

test('el job que despliega usa environment: production', () => {
  const deploy = job('deploy');
  assert.match(deploy, /environment:\n {6}name: production\n/);
  assert.match(deploy, /azure\/login@/);
  assert.match(deploy, /vars\.AZURE_CLIENT_ID/);
  // Ningún otro job toca Azure ni el entorno.
  for (const other of ['prepare', 'build']) {
    assert.doesNotMatch(job(other), /azure\/login|az vm run-command|vm-run\.sh/);
  }
});

test('cosign verify y verify-attestation preceden a azure/login y al despliegue', () => {
  const deploy = job('deploy');
  assert.match(deploy, /cosign verify "\$REF"/);
  assert.match(deploy, /cosign verify-attestation "\$REF" --type cyclonedx/);
  before(deploy, 'cosign verify "$REF"', 'azure/login@');
  before(deploy, 'cosign verify-attestation', 'azure/login@');
  before(deploy, 'azure/login@', 'vm-run.sh');
  // La verificación solo se omite en un rollback (imagen anterior ya verificada).
  assert.match(deploy, /Verify signature[^]*?if: needs\.prepare\.outputs\.action == 'deploy'/);
});

test('identidad restringida a este workflow en refs/heads/main y pruebas negativas', () => {
  assert.match(wf, /SIGNER_IDENTITY_REGEXP: '\^https:\/\/github\\\.com\/VaivenEnterprise\/VaivenApplication-Backend\/\\\.github\/workflows\/deploy-production\\\.yml@refs\/heads\/main\$'/);
  assert.doesNotMatch(wf, /deploy-staging/);
  assert.match(wf, /otra-org\/otro-repo/);
  assert.match(wf, /docker\.io\/library\/busybox/);
  assert.match(wf, /la verificación aceptó otra identidad/);
  assert.match(wf, /la verificación aceptó una imagen sin nuestra firma/);
});

test('se firma y atesta por digest con la plataforma configurable', () => {
  const build = job('build');
  assert.match(build, /cosign sign --yes "\$REF"/);
  assert.match(build, /cosign attest --yes --type cyclonedx/);
  assert.match(build, /--platform "\$IMAGE_PLATFORM"/);
  assert.match(build, /IMAGE_PLATFORM: \$\{\{ vars\.IMAGE_PLATFORM \|\| 'linux\/amd64' \}\}/);
  assert.match(build, /exit-code: '1'/);
  assert.match(build, /id-token: write/);
  // Nunca se reutiliza la etiqueta de staging (otra identidad).
  assert.match(build, /REG_TAG: prod-/);
});

test('despliegue solo por digest, rodante, con humo y rollback', () => {
  const deploy = job('deploy');
  assert.match(deploy, /PULL_IMAGE: .*format\('\{0\}@\{1\}'/);
  assert.match(deploy, /needs\.build\.outputs\.digest/);
  assert.doesNotMatch(deploy, /docker pull|PULL_IMAGE:.*:\$\{\{ needs\.prepare\.outputs\.tag/);
  assert.match(wf, /API_PORT: '443'/);
  assert.match(deploy, /\/healthz[^]*\/readyz[^]*\/api\/v1\/meta/);
  assert.match(deploy, /\.environment == "production"/);
  assert.match(deploy, /Automatic rollback/);
  assert.match(deploy, /MODE: rollback/);
});

test('vm-run.sh rechaza imágenes sin digest y pone la VM de datos primero', () => {
  assert.match(runner, /\*@sha256:\[0-9a-f\]\*/);
  assert.match(runner, /role=data/);
  assert.match(runner, /role=app/);
});

test('remote-deploy.sh exige digest en producción', () => {
  assert.match(remote, /ENV_NAME" = production \] && \[ "\$MODE" = deploy \]/);
  assert.match(remote, /producción exige PULL_IMAGE por digest/);
});

test('deploy-production.sh es solo rollback de emergencia', () => {
  assert.match(script, /--rollback/);
  assert.match(script, /MODE=rollback/);
  assert.doesNotMatch(script, /MODE=deploy|mode=deploy|PULL_IMAGE|COMPOSE_B64|docker pull|docker load/);
  assert.match(script, /solo admite --rollback/);
});
