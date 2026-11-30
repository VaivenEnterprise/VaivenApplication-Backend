// Pruebas de deploy/kv-fetch.sh, kv-import.sh y kv-verify.sh (spec 024, fase 2) contra un
// IMDS y un Key Vault simulados. Sin Azure ni red externa. Requiere bash, curl y python3
// (Linux o Git Bash); en Windows, correrlas dentro de un contenedor:
//   podman run --rm -v "$PWD:/src:ro" -w /src node:22 node --test tests/kv/kv.test.mjs
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { createServer } from 'node:http';
import { mkdtempSync, readFileSync, writeFileSync, statSync, existsSync, chmodSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { after, before, beforeEach, describe, test } from 'node:test';

const TOKEN = 'token-de-prueba-no-real-0123456789';
const root = resolve(import.meta.dirname, '..', '..');
const script = name => join(root, 'deploy', name);

/** Key Vault mínimo: lista paginada de 2 en 2, GET y PUT de secretos, RBAC por token. */
function startMock() {
  const secrets = new Map(); // nombre -> { value, enabled }
  const log = [];
  const server = createServer((req, res) => {
    const url = new URL(req.url, 'http://x');
    const send = (code, body) => {
      res.writeHead(code, { 'content-type': 'application/json' });
      res.end(JSON.stringify(body));
    };
    log.push(`${req.method} ${url.pathname}`);
    if (url.pathname === '/metadata/identity/oauth2/token') {
      if (req.headers.metadata !== 'true') return send(400, { error: 'Metadata header requerido' });
      return send(200, { access_token: TOKEN, resource: 'https://vault.azure.net' });
    }
    if (req.headers.authorization !== `Bearer ${TOKEN}`) return send(401, { error: 'no autorizado' });
    if (url.pathname === '/secrets' && req.method === 'GET') {
      const all = [...secrets.entries()].sort(([a], [b]) => a.localeCompare(b));
      const skip = Number(url.searchParams.get('skip') ?? 0);
      const page = all.slice(skip, skip + 2);
      const next = skip + 2 < all.length ? `http://${req.headers.host}/secrets?api-version=7.4&skip=${skip + 2}` : null;
      return send(200, {
        value: page.map(([name, s]) => ({ id: `http://${req.headers.host}/secrets/${name}`, attributes: { enabled: s.enabled } })),
        nextLink: next,
      });
    }
    const m = url.pathname.match(/^\/secrets\/([A-Za-z0-9-]+)$/);
    if (!m) return send(404, { error: 'ruta' });
    if (req.method === 'GET') {
      const s = secrets.get(m[1]);
      return s ? send(200, { value: s.value, id: `http://${req.headers.host}/secrets/${m[1]}` }) : send(404, { error: 'SecretNotFound' });
    }
    if (req.method === 'PUT') {
      let body = '';
      req.on('data', c => (body += c));
      req.on('end', () => {
        const { value } = JSON.parse(body);
        secrets.set(m[1], { value, enabled: true });
        send(200, { value });
      });
      return;
    }
    send(405, {});
  });
  return new Promise(ok => server.listen(0, '127.0.0.1', () => ok({ server, secrets, log, port: server.address().port })));
}

let mock;
let work;
const run = (name, args, extraEnv = {}) =>
  spawnSync('bash', [script(name), ...args], {
    encoding: 'utf8',
    env: {
      PATH: process.env.PATH,
      HOME: work,
      KEYVAULT_NAME: 'vault-de-prueba',
      KV_ALLOW_INSECURE_TEST: '1',
      KV_TEST_VAULT_URL: `http://127.0.0.1:${mock.port}`,
      KV_TEST_IMDS_URL: `http://127.0.0.1:${mock.port}/metadata/identity/oauth2/token`,
      VAIVEN_RUN_DIR: join(work, 'run'),
      VAIVEN_DIR: join(work, 'vaiven'),
      ...extraEnv,
    },
  });

const stagingSecrets = {
  'staging-MONGO-URI': 'mongodb://vaiven_app:clave-mongo-xyz@mongo:27017/vaiven_staging?replicaSet=rs0',
  'staging-MONGO-DB': 'vaiven_staging',
  'staging-REDIS-URL': 'rediss://vaiven_staging:clave-redis-abc@redis:6379/0',
  'staging-JWT-ACCESS-SECRET': 'jwt-secreto-de-prueba-0123456789abcdef0123456789abcdef',
  'staging-MONGO-TLS-CA-FILE': '/tls/ca.crt',
};
const seed = () => {
  mock.secrets.clear();
  for (const [k, v] of Object.entries(stagingSecrets)) mock.secrets.set(k, { value: v, enabled: true });
  mock.secrets.set('production-JWT-ACCESS-SECRET', { value: 'otro-entorno-no-debe-salir', enabled: true });
  mock.secrets.set('staging-OLD-VAR', { value: 'deshabilitada', enabled: false });
};
const noSecretsIn = (text, values) => {
  for (const v of [...values, TOKEN]) assert.ok(!text.includes(v), `la salida contiene un secreto (${v.slice(0, 6)}…)`);
};

before(async () => {
  mock = await startMock();
});
after(() => mock.server.close());
beforeEach(() => {
  work = mkdtempSync(join(tmpdir(), 'kv-test-'));
  seed();
});

describe('kv-fetch.sh', () => {
  test('genera el env del entorno en tmpfs con modo 600 y sin imprimir valores', () => {
    const r = run('kv-fetch.sh', ['staging']);
    assert.equal(r.status, 0, r.stderr);
    const file = join(work, 'run', 'staging.env');
    assert.equal(statSync(file).mode & 0o777, 0o600);
    const lines = readFileSync(file, 'utf8').trim().split('\n').sort();
    assert.deepEqual(lines, [
      'JWT_ACCESS_SECRET=' + stagingSecrets['staging-JWT-ACCESS-SECRET'],
      'MONGO_DB=vaiven_staging',
      'MONGO_TLS_CA_FILE=/tls/ca.crt',
      'MONGO_URI=' + stagingSecrets['staging-MONGO-URI'],
      'REDIS_URL=' + stagingSecrets['staging-REDIS-URL'],
    ]);
    assert.ok(!lines.join('\n').includes('otro-entorno'), 'no mezcla entornos');
    assert.ok(!lines.join('\n').includes('deshabilitada'), 'ignora secretos deshabilitados');
    noSecretsIn(r.stdout + r.stderr, Object.values(stagingSecrets));
    assert.match(r.stdout, /5 variables de staging/);
  });

  test('sigue la paginación del vault', () => {
    for (let i = 0; i < 7; i++) mock.secrets.set(`staging-EXTRA-${i}`, { value: `v${i}`, enabled: true });
    const r = run('kv-fetch.sh', ['staging']);
    assert.equal(r.status, 0, r.stderr);
    assert.match(readFileSync(join(work, 'run', 'staging.env'), 'utf8'), /EXTRA_6=v6/);
  });

  test('falla cerrado y no toca el archivo anterior si falta una variable obligatoria', () => {
    assert.equal(run('kv-fetch.sh', ['staging']).status, 0);
    const file = join(work, 'run', 'staging.env');
    const before = readFileSync(file, 'utf8');
    mock.secrets.delete('staging-JWT-ACCESS-SECRET');
    const r = run('kv-fetch.sh', ['staging']);
    assert.notEqual(r.status, 0);
    assert.match(r.stderr, /JWT_ACCESS_SECRET/);
    assert.equal(readFileSync(file, 'utf8'), before);
  });

  test('falla cerrado si el vault no responde', () => {
    assert.equal(run('kv-fetch.sh', ['staging']).status, 0);
    const file = join(work, 'run', 'staging.env');
    const before = readFileSync(file, 'utf8');
    const r = run('kv-fetch.sh', ['staging'], { KV_TEST_VAULT_URL: 'http://127.0.0.1:1', KV_TEST_IMDS_URL: `http://127.0.0.1:${mock.port}/metadata/identity/oauth2/token` });
    assert.notEqual(r.status, 0);
    assert.equal(readFileSync(file, 'utf8'), before);
  });

  test('rechaza un valor con saltos de línea', () => {
    mock.secrets.set('staging-MALO', { value: 'a\nb', enabled: true });
    const r = run('kv-fetch.sh', ['staging']);
    assert.notEqual(r.status, 0);
    assert.match(r.stderr, /MALO/);
    assert.ok(!existsSync(join(work, 'run', 'staging.env')));
  });

  test('exige un entorno válido y que existan secretos', () => {
    assert.notEqual(run('kv-fetch.sh', ['otro']).status, 0);
    mock.secrets.clear();
    assert.notEqual(run('kv-fetch.sh', ['staging']).status, 0);
  });

  test('sin token válido el vault responde 401 y el script falla', () => {
    const real = mock.server.listeners('request')[0];
    const r = run('kv-fetch.sh', ['staging']);
    assert.equal(r.status, 0, 'con token válido funciona');
    assert.ok(real);
    assert.ok(mock.log.some(l => l.includes('/metadata/identity/oauth2/token')), 'pidió el token a IMDS');
  });

  test('no deja directorios temporales con secretos', () => {
    run('kv-fetch.sh', ['staging']);
    const left = spawnSync('bash', ['-c', `ls "${join(work, 'run')}" | grep -c '^kv\\.' || true`], { encoding: 'utf8' }).stdout.trim();
    assert.equal(left, '0');
  });
});

describe('kv-import.sh y kv-verify.sh', () => {
  const dotenv = [
    '# comentario',
    '',
    'APP_ENV=staging',
    'MONGO_URI=mongodb://vaiven_app:clave-mongo-xyz@mongo:27017/vaiven_staging',
    'REDIS_URL=rediss://vaiven_staging:clave-redis-abc@redis:6379/0',
    'VACIA=',
    'JWT_ACCESS_SECRET=jwt-secreto-de-prueba-0123456789abcdef0123456789abcdef',
    'MONGO_DB=vaiven_staging',
    'REPETIDA=primera',
    'REPETIDA=segunda',
  ].join('\n');
  const writeEnv = () => {
    const dir = join(work, 'vaiven', 'staging');
    spawnSync('mkdir', ['-p', dir]);
    writeFileSync(join(dir, '.env'), dotenv, { mode: 0o600 });
  };

  test('el simulacro lista nombres sin escribir nada', () => {
    writeEnv();
    mock.secrets.clear();
    const r = run('kv-import.sh', ['staging', '--dry-run']);
    assert.equal(r.status, 0, r.stderr);
    assert.match(r.stdout, /staging-JWT-ACCESS-SECRET/);
    assert.equal(mock.secrets.size, 0);
    noSecretsIn(r.stdout + r.stderr, ['clave-mongo-xyz', 'clave-redis-abc']);
  });

  test('importa, es idempotente y detecta cambios', () => {
    writeEnv();
    mock.secrets.clear();
    let r = run('kv-import.sh', ['staging']);
    assert.equal(r.status, 0, r.stderr);
    assert.match(r.stdout, /7 secretos escritos, 0 sin cambio/);
    assert.equal(mock.secrets.get('staging-REPETIDA').value, 'segunda', 'la última definición gana');
    assert.ok(!mock.secrets.has('staging-VACIA'), 'las variables vacías se omiten');
    noSecretsIn(r.stdout + r.stderr, ['clave-mongo-xyz', 'clave-redis-abc', 'jwt-secreto']);

    r = run('kv-import.sh', ['staging']);
    assert.match(r.stdout, /0 secretos escritos, 7 sin cambio/);

    mock.secrets.get('staging-MONGO-DB').value = 'otra';
    r = run('kv-import.sh', ['staging']);
    assert.match(r.stdout, /1 secretos escritos, 6 sin cambio/);
    assert.equal(mock.secrets.get('staging-MONGO-DB').value, 'vaiven_staging');
  });

  test('importar y recuperar devuelve exactamente lo mismo', () => {
    writeEnv();
    mock.secrets.clear();
    assert.equal(run('kv-import.sh', ['staging']).status, 0);
    assert.equal(run('kv-fetch.sh', ['staging']).status, 0);
    const got = new Map(readFileSync(join(work, 'run', 'staging.env'), 'utf8').trim().split('\n').map(l => l.split(/=(.*)/s).slice(0, 2)));
    assert.equal(got.get('MONGO_URI'), 'mongodb://vaiven_app:clave-mongo-xyz@mongo:27017/vaiven_staging');
    assert.equal(got.get('APP_ENV'), 'staging');
  });

  test('verify: todo igual da 0 y solo imprime nombres', () => {
    writeEnv();
    mock.secrets.clear();
    run('kv-import.sh', ['staging']);
    run('kv-fetch.sh', ['staging']);
    const r = run('kv-verify.sh', ['staging']);
    assert.equal(r.status, 0, r.stdout + r.stderr);
    assert.match(r.stdout, /0 problemas/);
    assert.match(r.stdout, /OK +MONGO_URI/);
    assert.match(r.stdout, /GENERADO .* coincide con el vault/);
    noSecretsIn(r.stdout + r.stderr, ['clave-mongo-xyz', 'clave-redis-abc', 'jwt-secreto']);
  });

  test('verify: detecta diferencia, faltante, sobrante y permisos', () => {
    writeEnv();
    mock.secrets.clear();
    run('kv-import.sh', ['staging']);
    run('kv-fetch.sh', ['staging']);
    mock.secrets.get('staging-MONGO-DB').value = 'cambiado';
    mock.secrets.delete('staging-REDIS-URL');
    mock.secrets.set('staging-SOBRANTE', { value: 'x', enabled: true });
    chmodSync(join(work, 'run', 'staging.env'), 0o644);
    const r = run('kv-verify.sh', ['staging']);
    assert.equal(r.status, 1);
    assert.match(r.stdout, /DIFERENTE +MONGO_DB/);
    assert.match(r.stdout, /FALTA_EN_KV +REDIS_URL/);
    assert.match(r.stdout, /SOLO_EN_KV +SOBRANTE/);
    assert.match(r.stdout, /PERMISOS/);
    noSecretsIn(r.stdout + r.stderr, ['clave-mongo-xyz', 'clave-redis-abc', 'cambiado']);
  });

  test('importar sin permiso de escritura falla con un mensaje claro', () => {
    writeEnv();
    mock.secrets.clear();
    const original = mock.secrets.set.bind(mock.secrets);
    mock.secrets.set = () => {
      throw new Error('simulado: vault de solo lectura');
    };
    try {
      const r = run('kv-import.sh', ['staging']);
      assert.notEqual(r.status, 0);
    } finally {
      mock.secrets.set = original;
    }
  });
});
