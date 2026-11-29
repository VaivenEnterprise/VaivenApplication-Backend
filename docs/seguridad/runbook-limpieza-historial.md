# Runbook: limpieza del historial (cierre de H1 / P-3)

> **Solo documentación.** Lo ejecuta la **cuenta dueña de `VaivenEnterprise`** (tiene permiso de administrador sobre el repositorio y puede abrir un caso con GitHub Support). Reescribe el historial y exige push forzado: no se ejecuta sin acuerdo del equipo (Art. XI). Contexto y decisiones en `docs/seguridad/remediacion-2026-11.md` (§5, P-3). **Nada de lo que sigue se ha ejecutado.**

**Qué se elimina:** el blob `36f7ffe68452c5d6b4bbc0d52a523abbe222cf19` (`Claude outputs/_tmp/repo11.tgz`, commit `7ad4f00`), que contiene un `.env` con credenciales de Cloudinary y un `JWT_ACCESS_SECRET`. Está en `develop` y en `spec/SPEC-11`; `main` no. **Rotar (P-1 y P-2) es lo que protege**; esto reduce la exposición futura, porque todo clon o fork hecho desde el 9 de noviembre ya tiene el archivo.

## 0. Prerrequisitos

- [ ] P-1 (Cloudinary) y P-2 (`JWT_ACCESS_SECRET` en staging y producción) hechos y verificados. Sin esto, la limpieza no resuelve nada.
- [ ] Aviso al equipo (4 personas), con fecha y hora de la ventana: fusionen o respalden su trabajo pendiente; nadie hace push ni abre PR durante la ventana.
- [ ] Congelar merges: no fusionar PR y pausar `deploy-staging.yml` si hay un despliegue pendiente. Una persona confirma por escrito que no queda nada en cola.
- [ ] Herramientas: `git` 2.34+, `git-filter-repo` (`pip install git-filter-repo`), `gh`, `gitleaks`, `python3`, `jq`.
- [ ] **Respaldo espejo guardado fuera del repositorio** (disco cifrado o almacenamiento privado, nunca dentro de una copia de trabajo ni en un servicio compartido):
  ```bash
  git clone --mirror https://github.com/VaivenEnterprise/VaivenApplication-Backend.git vaiven-backup.git
  tar czf vaiven-backup-$(date -u +%Y%m%dT%H%MZ).tgz vaiven-backup.git
  sha256sum vaiven-backup-*.tgz > vaiven-backup.sha256
  ```
  El espejo contiene el secreto viejo (ya rotado): trátalo como sensible y bórralo cuando el cierre esté verificado y pasen los días de gracia que acuerde el equipo.
- [ ] Exportar el ruleset **antes** (ver §4).

## 1. Identificar exactamente qué se elimina (solo lectura)

Trabaja en un clon espejo **nuevo** (distinto del respaldo):

```bash
git clone --mirror https://github.com/VaivenEnterprise/VaivenApplication-Backend.git vaiven-work.git
cd vaiven-work.git
```

1. **Ramas, tags y refs que alcanzan el blob** (todas las refs, incluidas `refs/pull/*`, que el espejo trae):
   ```bash
   # commits que añaden o borran la ruta
   git log --all --oneline --diff-filter=AD -- 'Claude outputs/'
   # ¿qué refs alcanzan el commit 7ad4f00?
   git for-each-ref --contains 7ad4f00 --format='%(refname)'
   # ¿existe el blob?
   git cat-file -t 36f7ffe68452c5d6b4bbc0d52a523abbe222cf19
   # rutas bajo las que aparece
   git rev-list --all --objects | grep -E '36f7ffe6|Claude outputs'
   ```
   Anota la lista de refs: son las ramas que hay que forzar (§5) y las `refs/pull/*` que requieren GitHub Support (§3).
2. **Otros hallazgos** (no asumas que solo hay uno):
   ```bash
   # blobs comprimidos con secretos, por firma de bytes, sin baseline (desde un clon normal con el script)
   python3 scripts/scan-archives.py --history
   # secretos en texto en todo el historial
   gitleaks git --log-opts="--all" --redact -v .
   ```
   Cada hallazgo distinto del blob conocido se registra (regla, contenedor y ruta; nunca el valor), se **rota primero** y se añade a la lista de paths del §2.
3. Confirma que `main` no contiene el blob: `git rev-list main --objects | grep 36f7ffe6` no debe devolver nada.

## 2. Reescribir con `git filter-repo` (en `vaiven-work.git`)

Para el caso conocido, elimina la ruta exacta. Añade un `--path` por cada hallazgo adicional del §1.

```bash
git filter-repo --invert-paths --path "Claude outputs/" --force
```

Alternativa por blob exacto (solo si la ruta tiene contenido legítimo en otro commit):

```bash
echo '36f7ffe68452c5d6b4bbc0d52a523abbe222cf19' > blobs-a-eliminar.txt
git filter-repo --strip-blobs-with-ids blobs-a-eliminar.txt --force
```

`filter-repo` quita el `origin`: vuelve a añadirlo solo para el push (§5). Verifica antes de publicar:

```bash
git rev-list --all --objects | grep -E 'Claude outputs|36f7ffe6'   # sin salida
git cat-file -e 36f7ffe68452c5d6b4bbc0d52a523abbe222cf19           # debe fallar
git branch -a; git tag                                             # las mismas ramas y tags que antes
```

Compara el número de commits por rama con el espejo respaldado (`git rev-list --count <rama>`); la diferencia debe ser solo los commits que tocaban la ruta.

## 3. Refs de pull request y GitHub Support

GitHub conserva `refs/pull/*/head` y `refs/pull/*/merge` (por ejemplo, el PR #61). **No se pueden reescribir ni borrar con un push**, y el blob sigue accesible por su SHA, por la vista de los commits antiguos y por forks hasta que GitHub haga la purga. Hay que abrir un caso en <https://support.github.com/contact> (categoría de eliminación de datos sensibles), desde la cuenta dueña, **después** del force-push (§5) y antes de dar por cerrado el incidente.

Texto de la solicitud (rellena los datos entre corchetes):

> Asunto: Solicitud de eliminación de datos sensibles en caché y en refs de pull request (VaivenEnterprise/VaivenApplication-Backend)
>
> Somos dueños del repositorio `VaivenEnterprise/VaivenApplication-Backend`. Un archivo comprimido (blob `36f7ffe68452c5d6b4bbc0d52a523abbe222cf19`, ruta original `Claude outputs/_tmp/repo11.tgz`, introducido en el commit `7ad4f00`) contenía credenciales. Ya las rotamos y revocamos. El [FECHA] reescribimos el historial con `git filter-repo` y publicamos las ramas con push forzado; el objeto ya no es alcanzable desde ninguna rama ni tag.
>
> Solicitamos: (1) ejecutar la recolección de basura del repositorio y de su red de forks para eliminar el objeto; (2) purgar las vistas en caché de los commits y blobs afectados; (3) eliminar o reescribir las refs `refs/pull/*` que aún lo alcanzan, entre ellas la del PR #61 y [LISTA DE PR DEL §1]. Lista de commits afectados: [SHA de commits anteriores a la reescritura, del respaldo]. No incluimos ningún valor secreto en esta solicitud.

Guarda el número de caso en `memoria.md`. Mientras GitHub no confirme, el cierre queda **parcial**: se anota como riesgo residual con fecha.

Forks: revisa *Insights → Forks*; si existen, pide a sus dueños que los borren o los resincronicen. Menciona la red de forks en la solicitud.

## 4. Ruleset `Vaiven protected branches`: desactivar y restaurar exactamente

El ruleset (`.github/rulesets/protected-branches.json`) protege `main` y `develop` con `non_fast_forward`, por lo que el force-push se rechaza. Se desactiva solo durante el push y se restaura sin cambios.

1. **Exportar antes** (en una carpeta fuera del repositorio):
   ```bash
   gh api repos/VaivenEnterprise/VaivenApplication-Backend/rulesets --jq '.[] | {id,name,enforcement}'
   ID=<id del ruleset "Vaiven protected branches">
   gh api repos/VaivenEnterprise/VaivenApplication-Backend/rulesets/$ID > ruleset-antes.json
   ```
2. **Desactivar** (Settings → Rules → Rulesets → *Vaiven protected branches* → Enforcement status: *Disabled*; o por API):
   ```bash
   gh api -X PUT repos/VaivenEnterprise/VaivenApplication-Backend/rulesets/$ID -f enforcement=disabled
   ```
   `bypass_actors` está vacío a propósito: no se agregan actores de bypass; se desactiva todo el ruleset por el menor tiempo posible.
3. Haz el force-push (§5).
4. **Restaurar** inmediatamente:
   ```bash
   gh api -X PUT repos/VaivenEnterprise/VaivenApplication-Backend/rulesets/$ID -f enforcement=active
   gh api repos/VaivenEnterprise/VaivenApplication-Backend/rulesets/$ID > ruleset-despues.json
   ```
5. **Comparar** (solo puede cambiar `updated_at`, si aparece):
   ```bash
   diff <(jq -S 'del(.updated_at)' ruleset-antes.json) <(jq -S 'del(.updated_at)' ruleset-despues.json) && echo "IDENTICO"
   # y contra el archivo versionado:
   F='{name,target,enforcement,bypass_actors,conditions,rules}'
   diff <(jq -S "$F" ruleset-despues.json) <(jq -S "$F" .github/rulesets/protected-branches.json) && echo "IGUAL AL REPO"
   ```
   Si hay cualquier diferencia, restáurala desde `ruleset-antes.json` antes de reabrir la ventana. Si existen protecciones clásicas de rama, expórtalas y restáuralas igual (`gh api repos/.../branches/<rama>/protection`).

## 5. Force-push de todas las ramas

Con el ruleset desactivado, desde `vaiven-work.git`:

```bash
git remote add origin https://github.com/VaivenEnterprise/VaivenApplication-Backend.git
git push origin --force --all
git push origin --force --tags
```

No uses `--mirror`: intentaría escribir `refs/pull/*`, que GitHub rechaza. Si alguna rama sigue rechazada, revisa que el ruleset esté realmente desactivado. Después restaura el ruleset (§4.4) y compara.

Confirma en GitHub que `develop`, `main` y las ramas `spec/*` tienen el historial nuevo (los SHA cambian desde el primer commit afectado).

## 6. Re-clonado obligatorio de los 4 integrantes

Cada persona, **sin excepción**:

1. Guardar el trabajo local como parche: `git diff > mi-trabajo.patch` (o `git format-patch origin/develop` para commits locales).
2. Borrar la copia de trabajo vieja y clonar de nuevo: `git clone https://github.com/VaivenEnterprise/VaivenApplication-Backend.git`.
3. Reaplicar con `git apply` o `git cherry-pick` desde el parche.
4. **No** usar `git pull`, `git fetch` + `merge` ni `git push --force` desde la copia vieja: reintroduciría el blob. Las ramas locales viejas se borran.
5. Confirmar por escrito al responsable. Los `worktrees` y las copias en otros equipos o en CI también.

Las ramas con PR abierto se vuelven a basar sobre la nueva `develop` (`git rebase --onto`); los PR cuyo `head` quedó huérfano se cierran y se reabren.

## 7. Secret scanning y Push protection

Con permiso de administrador en el repositorio (cambia ajustes del repositorio: lo hace la cuenta dueña, con acuerdo previo):

- Settings → **Code security** (en la organización: Settings → Code security → *Global settings*, para activarlo por defecto) → **Secret scanning** → *Enable*.
- En la misma pantalla: **Push protection** → *Enable* (bloquea el push que contenga un secreto reconocido).
- Opcional, si el plan lo permite: *Validity checks* y *Non-provider patterns*.
- Verifica con `gh api repos/VaivenEnterprise/VaivenApplication-Backend --jq '.security_and_analysis'` que `secret_scanning` y `secret_scanning_push_protection` estén en `enabled`. Un repositorio privado necesita GitHub Secret Protection; si el plan no lo incluye, regístralo en `riesgos-aceptados.md`.
- Revisa *Security → Secret scanning* por alertas históricas y ciérralas con el motivo *revoked* una vez confirmada la rotación.

## 8. Verificación de cierre

En un **clon nuevo** (no el espejo de trabajo), sin baseline:

```bash
git clone https://github.com/VaivenEnterprise/VaivenApplication-Backend.git verif && cd verif
git cat-file -e 36f7ffe68452c5d6b4bbc0d52a523abbe222cf19 && echo "FALLO: sigue presente" || echo "OK: blob ausente"
git rev-list --all --objects | grep -E 'Claude outputs|36f7ffe6'          # sin salida
python3 scripts/scan-archives.py --history                                 # sin --baseline: 0 hallazgos
gitleaks git --log-opts="--all" --redact                                   # 0 hallazgos
```

Luego, en una PR aparte, borra la línea de `36f7ffe6…` de `.archive-scan-baseline` (y el comentario que la explica) para que CI vuelva a fallar si reaparece, y verifica que el job de gitleaks pase **sin** baseline. Marca el cierre en `memoria.md` con fecha, número de caso de GitHub Support y el resultado de los cuatro comandos (sin valores).

Criterio de cierre de H1: los cuatro comandos limpios en clon nuevo, ruleset idéntico al del repositorio, Secret scanning y Push protection activos, los 4 integrantes re-clonados y caso de GitHub Support abierto (cierre total al recibir su confirmación).

### Cierre del paso 4 de P-2

Pendiente en `remediacion-2026-11.md` §4: probar con una cuenta de prueba (no real) en staging que el secreto nuevo funciona de punta a punta.

```bash
# 1. login de la cuenta de prueba: guarda refresh_token y access_token sin imprimirlos en logs compartidos
# 2. refresh con el secreto nuevo
curl -sS -X POST https://<host-staging>/api/v1/auth/refresh -H 'Content-Type: application/json' -d '{"refresh_token":"<refresh>"}'
# 3. usar el access_token nuevo
curl -sS -o /dev/null -w '%{http_code}\n' https://<host-staging>/api/v1/me -H "Authorization: Bearer <access nuevo>"   # esperado: 200
```

Esperado: refresh = 200 y `GET /me` = 200 con el token emitido tras la rotación; un token anterior a la rotación = 401. Anota fecha y códigos (sin valores) en `memoria.md` y en `remediacion-2026-11.md` §4.

## 9. Reversión si algo sale mal

- **Antes del push:** descarta `vaiven-work.git`; el remoto no cambió.
- **Después del push, con un problema** (ramas perdidas, PR rotos, commits que faltan): con el ruleset aún desactivado, restaura desde el espejo respaldado:
  ```bash
  cd vaiven-backup.git
  git push --force --all  https://github.com/VaivenEnterprise/VaivenApplication-Backend.git
  git push --force --tags https://github.com/VaivenEnterprise/VaivenApplication-Backend.git
  ```
  Esto **vuelve a publicar el blob**: úsalo solo para recuperar el trabajo y repite el procedimiento tras corregir la causa. Las credenciales ya están rotadas, así que el costo es la exposición del archivo, no un acceso vivo.
- Restaura siempre el ruleset desde `ruleset-antes.json` (§4) y compara.
- Una rama puntual dañada: recréala desde el espejo (`git push origin <sha>:refs/heads/<rama>`).
- Registra el incidente en `memoria.md` y avisa al equipo antes de reintentar.

## Registro de ejecución (rellenar al ejecutar)

| Dato | Valor |
|---|---|
| Fecha y ventana | |
| Quién ejecutó / quién observó | |
| SHA de `develop` antes y después | |
| Ubicación y sha256 del respaldo | |
| Ruleset antes = después | sí / no |
| Caso de GitHub Support | |
| Secret scanning y Push protection | activos / no |
| 4 integrantes re-clonados | |
| Verificación §8 (4 comandos) | |
| Paso 4 de P-2 | |
