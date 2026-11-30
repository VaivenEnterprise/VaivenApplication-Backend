# Arquitectura DevSecOps a costo incremental cero

**Corte:** 29 de noviembre de 2026, Ciudad de México. **Puntaje de referencia:** 61/100 sobre el backend desplegado en staging. **Meta verificable:** 81/100 al cerrar los siete paquetes de la rúbrica. Los sustitutos de esta propuesta se presentan con su evidencia y alcance para que quien evalúa pueda decidir si los acepta. El crédito educativo es temporal y su aplicación depende de la cuenta y elegibilidad del proyecto. [Rúbrica y paquetes](https://github.com/VaivenEnterprise/VaivenApplication-Backend/blob/5be4531/docs/calidad/evaluacion-qa-devsecops-2026-11-28.md#7-plan-priorizado) · [Azure for Students](https://learn.microsoft.com/azure/education-hub/about-azure-for-students) · [Límite de gasto de Azure](https://learn.microsoft.com/azure/cost-management-billing/manage/spending-limit)

## Arquitectura y presupuesto

~~~text
Móvil → HTTPS → Go / chi → puertos de aplicación → MongoDB por red privada
                         ↘ Redis para revocación y límites, MongoDB como autoridad
Go → slog JSON → log rotado por nodo → colector restringido → alertas sanitizadas
MongoDB → mongodump cifrado → copia privada fuera de la VM → restauración aislada
PR → runner público estándar → SAST/SCA y pruebas de roles → evidencia por SHA
~~~

Las claves se cargan en `cmd/api` y se inyectan hacia el adaptador que cifra. El dominio y los casos de uso conservan sus tipos y puertos. El logging HTTP y de autenticación emite campos estructurados. La auditoría de acciones sensibles persiste por separado en MongoDB. Operación, pruebas y verificación de respaldos viven en scripts y en `cmd/admin`.

| Eje | Recurso actual o gratuito | Límite real | Evidencia de una alternativa a costo cero |
|---|---|---|---|
| Claves | Archivos de entorno protegidos, cifrado de Go, GitHub OIDC para despliegues | La persona con control de la VM puede leer secretos de ejecución. OIDC del despliegue no protege las llaves de datos de la aplicación. | Cifrado autenticado por campo, inventario de `key_id`, rotación de dos fases y prueba de reversión. |
| Registros | `slog`, rotación local de Docker y alertas del repositorio | Un nodo caído pierde acceso a sus logs locales. GitHub programa con retrasos y Log Analytics puede cobrar por ingesta, retención y exportación. | Colector de ambos nodos con confirmación de lotes, límite local y medición de cobertura. Bitácora verificable para acciones sensibles. |
| MongoDB | Replica set existente, herramientas de respaldo y almacenamiento privado sujeto a cuota | El despliegue de VAIVÉN tiene un solo nodo de datos. Un respaldo sirve para recuperar datos después de una caída. | Restauración repetida y medición RPO/RTO. Atlas Free como piloto de disponibilidad alternativa, sujeto al diseño y reglas del proyecto. |
| Autodiagnóstico | Runners estándar para repositorios públicos, análisis Go, pruebas y ZAP | Herramientas automáticas tienen límites de rutas, identidades y lógica de negocio. | Matriz de roles por ruta, regresiones, informe de hallazgos, segunda revisión y resultados sobre el SHA candidato. |

Registrar el costo de los recursos existentes por separado del gasto incremental. Azure for Students ofrece crédito de USD 100 por un año para estudiantes elegibles, bajo sus condiciones. VAIVÉN exige la cuenta institucional del proyecto y sus recursos actuales. No se presupuesta una migración de cuenta ni se quita el límite de gasto. Log Analytics queda como opción sujeta a presupuesto. Su límite diario puede excederse antes de detener la ingesta. [Azure for Students](https://learn.microsoft.com/azure/education-hub/about-azure-for-students) · [Costos de Azure Monitor](https://learn.microsoft.com/en-us/azure/azure-monitor/fundamentals/cost-usage) · [Límite diario de ingesta](https://learn.microsoft.com/en-us/azure/azure-monitor/logs/daily-cap) · [GitHub Actions para repositorios públicos](https://docs.github.com/en/actions/concepts/billing-and-usage)

## 1. Claves y secretos

- Mantener valores reales fuera de git, imágenes, argumentos de proceso y artefactos de CI. Inyectar por entorno en cada VM con permisos mínimos y validar en arranque la clave activa y las claves de lectura. Usar credenciales separadas para escritura de datos, cifrado de archivos y firma de sesiones.
- Empezar por factores TOTP cuando esté lista la SPEC-019. Proteger cada campo de MongoDB con AES-256-GCM y datos asociados que fijen versión, entorno, identificador del registro, campo e identificador de clave. Una copia de MongoDB sin la clave carece del contenido claro del campo. Mantener la clave de la aplicación fuera de MongoDB y separar custodios y lugares de respaldo según los recursos existentes.
- Distribuir la nueva clave de lectura a todas las réplicas antes de activarla para escritura. Recifrar por lotes con actualización condicional sobre el valor previo y contar los documentos restantes por `key_id`. Retirar la clave anterior después de comprobar recuperación y ventana de respaldos. Conservar una copia de recuperación de las claves necesarias para restaurar archivos aún vigentes. Si una clave se compromete, tratarla como incidente y ajustar esa ventana.
- La clave de cifrado de campos es independiente de la firma de JWT. Para una futura rotación de firma, desplegar verificación con ambas claves antes de emitir con la nueva. Mantener la anterior solo durante la vigencia máxima del token legado más el desfase admitido, con algoritmo, emisor y audiencia fijados. Probar refresh, logout, revocación y sesión previa antes de retirar la clave.

Ejemplo autónomo para Go 1.24+. El mapa se construye al arrancar y se trata como inmutable. El llamador proporciona identificadores estables y obtiene la clave activa de configuración protegida. El generador de nonce de Go añade el nonce aleatorio al cifrado y exige rotar antes de 2^32 escrituras por clave. [API oficial de Go](https://pkg.go.dev/crypto/cipher#NewGCMWithRandomNonce)

~~~go
package fieldcrypto

import (
    "crypto/aes"
    "crypto/cipher"
    "errors"
    "strconv"
    "strings"
)

type Sealed struct {
    KeyID string `bson:"key_id"`
    Value []byte `bson:"value"`
}

func associatedData(env, record, field, kid string) []byte {
    return []byte(strings.Join([]string{
        "vaiven-field:v1", strconv.Quote(env), strconv.Quote(record),
        strconv.Quote(field), strconv.Quote(kid),
    }, "|"))
}

func gcm(key []byte) (cipher.AEAD, error) {
    if len(key) != 32 {
        return nil, errors.New("clave de campo ausente o inválida")
    }
    block, err := aes.NewCipher(key)
    if err != nil {
        return nil, err
    }
    return cipher.NewGCMWithRandomNonce(block)
}

func Seal(keys map[string][]byte, active, env, record, field string, clear []byte) (Sealed, error) {
    if active == "" {
        return Sealed{}, errors.New("falta la clave activa")
    }
    aead, err := gcm(keys[active])
    if err != nil {
        return Sealed{}, err
    }
    data := aead.Seal(nil, nil, clear, associatedData(env, record, field, active))
    return Sealed{KeyID: active, Value: data}, nil
}

func Open(keys map[string][]byte, env, record, field string, sealed Sealed) ([]byte, error) {
    aead, err := gcm(keys[sealed.KeyID])
    if err != nil {
        return nil, err
    }
    return aead.Open(nil, nil, sealed.Value, associatedData(env, record, field, sealed.KeyID))
}
~~~

## 2. Registros centralizados

Reutilizar `log/slog`. En la frontera HTTP registrar método, plantilla de ruta, estado, latencia y el ID de petición del servidor. Mantener `requestId` y `durationMs` en el backend actual. En el colector se pueden mapear a `request_id` y `latency_ms`. Tras autenticación, anexar solo el rol verificado y un seudónimo del sujeto derivado con HMAC de ámbito de registro. Truncar IP de origen normalizada a IPv4 /24 o IPv6 /48 según el criterio del repositorio. Usar lista de campos permitidos y tipos cerrados. Omitir cuerpos, query strings, cabeceras, cookies, contactos, IP completa y credenciales. Tratar ID de petición enviado por clientes como dato no fiable, conservar el identificador público según el contrato y usar para auditoría un correlador con origen controlado por el servidor.

~~~json
{"time":"2026-11-29T12:00:00Z","msg":"security_event","request_id":"req-sintetica","route":"/items/{id}","actor_ref":"sujeto-sintetico","role":"user","ip_prefix":"192.0.2.0/24","event":"authz.forbidden","result":"denied","status":403,"latency_ms":3}
~~~

**Recolección propuesta.** Mantener rotación de 10 MiB × 3 por contenedor, como en el repositorio. Un lector por nodo obtiene los logs vía la interfaz soportada de Docker y exporta únicamente el conjunto permitido por lotes, mediante un canal privado autenticado, hacia un colector en capacidad ya disponible. Evitar exponer el socket de Docker a la red o al colector. Guardar el cursor por nodo y contenedor, avanzar solo tras confirmación durable y deduplicar por identificador de evento. Alertar si falla el origen, si se atrasa el cursor o si la rotación ya eliminó registros pendientes. Si se aloja el colector en una VM existente, comprobar disco y memoria antes de activarlo. Esa topología conserva riesgos de disponibilidad y retención. [Rotación y acceso a logs de Docker](https://docs.docker.com/engine/logging/drivers/json-file/)

Para A1–A4, medir minutos sin cobertura además del tiempo entre ejecuciones. La corrida programada actual usa una ventana de 35 min y en el corte solo 2 de 19 intervalos cumplieron seis horas. Usar la recepción real de A3–A6 para acreditar entrega y acuse. La base de auditoría de la SPEC-020 requiere permisos de solo insertar y leer, verificación de cadena y publicación del hash de cabeza en un medio separado que pueda revisarse. Sin un ancla externa, un administrador de la base puede reescribir la cadena. [Evidencia C-10](c10-2026-11-29.md)

## 3. MongoDB, continuidad y recuperación

**Ruta compatible con VAIVÉN.** Mantener el MongoDB privado existente. Ejecutar `scripts/backup.sh staging --offsite` desde el procedimiento autorizado, comenzar con el intervalo diario como objetivo propuesto y medir duración, carga y cuota antes de activar la programación. Programar en la VM existente con `systemd` y `flock`, evitar solapamientos y alertar por edad de la última copia offsite recuperable. Rotar los archivos locales y controlar por separado el espacio y la retención remotos. El destino remoto debe estar fuera de la VM, con acceso privado, cuota verificada y cifrado antes de subir. Guardar las claves de recuperación y huellas de referencia en custodia separada.

~~~ini
# vaiven-backup-staging.timer
[Timer]
OnCalendar=*-*-* 03:30:00 UTC
Persistent=true
[Install]
WantedBy=timers.target

# vaiven-backup-staging.service
[Service]
Type=oneshot
UMask=0077
ExecStart=/usr/bin/flock -n /run/lock/vaiven-backup-staging.lock /bin/bash /opt/vaiven/ops/backup.sh staging --offsite
~~~

El script actual crea un archivo AES-CBC con PBKDF2. La validación de dos huellas externas mejora la integridad del flujo legado. Protege el archivo cifrado y el manifiesto siempre que se obtengan las huellas al crear la copia y se custodien en otro canal de confianza. Una mejora posterior puede usar un contenedor con cifrado autenticado y un manifiesto autenticado versionado.

~~~bash
# Al crear el respaldo, conservar el archivo resultante en custodia separada.
umask 077
{ sha256sum < "$backup" | cut -d ' ' -f1
  sha256sum < "$backup.counts.json" | cut -d ' ' -f1
} > "$trusted_checksums"

# Ensayo con copia offsite y base de comprobación de staging.
bash /opt/vaiven/ops/restore.sh "cloudinary:$backup_id" \
  --trusted-checksums "$trusted_checksums" --db vaiven_restore_drill
~~~

Ejecutar el ensayo inicialmente con datos sintéticos. Medir **RPO observado** como tiempo entre el momento de incidente simulado y el último estado recuperable y verificado. Medir **RTO observado** desde la declaración del incidente hasta restaurar, comprobar índices y relaciones, y pasar el humo en un servicio aislado. Usar eventos sintéticos con marcas antes y después de la copia para confirmar el punto recuperado. Un dump con `--db` sin oplog puede capturar colecciones en instantes distintos durante escrituras. Para ensayar consistencia estricta, usar ventana de escritura detenida en una copia aislada o diseñar y aprobar un respaldo completo de replica set con oplog. El respaldo actual no acredita recuperación puntual. [Herramientas MongoDB y limitaciones de oplog](https://www.mongodb.com/docs/database-tools/mongodump/#std-option-mongodump.--oplog)

**Atlas Free/M0 como piloto aparte.** Atlas Free tiene un replica set de tres nodos administrados en regiones compatibles, incluidas algunas de Azure. No ofrece backups gestionados, Private Link, pruebas de failover programadas por el cliente ni `mongodump --oplog`. Evaluar solo con datos sintéticos, salida conocida y lista de acceso restringida, TLS y credenciales exclusivas. Medir cuotas, latencia y comportamiento del driver Go, sin prometer SLA ni alta disponibilidad regional. Para usarlo con datos del proyecto se requiere autorizar el cambio de topología de la constitución, que prescribe MongoDB en la VM, y probar la migración y reversión. [Límites de Atlas Free](https://www.mongodb.com/docs/atlas/reference/free-shared-limitations/) · [Regiones de Azure en Atlas](https://www.mongodb.com/docs/atlas/reference/microsoft-azure/) · [Restricciones de mongodump en M0](https://www.mongodb.com/docs/database-tools/mongodump/mongodump-behavior/#using-mongodump-on-atlas-free-and-shared-tier-clusters)

## 4. Autodiagnóstico de AppSec

Ejecutar con las versiones fijadas en CI. `golangci-lint` ya incluye `gosec`. `govulncheck` aporta alcance de dependencias Go. Conservar los escaneos de secretos, SBOM, Trivy y Semgrep existentes. En las rutas del contrato, validar sin sesión, sesión válida del propietario y sesión válida de un tercero. Verificar 403 o 404 según el contrato, ausencia de efectos, separación de roles y 429 con `Retry-After` al rebasar el umbral. Verificar rutas de administración con identidad sintética de administrador y de usuario regular. [Go Vulnerability Management](https://go.dev/doc/security/vuln/)

~~~bash
golangci-lint run
govulncheck ./...
go test ./cmd/api -run 'TestEveryOperationIsClassified|TestProtectedOperationsRequireSession|TestAdminOperationsRejectUsers'
go test -tags=integration ./internal/bookings/adapter/http ./internal/incidents/adapter/http
~~~

Mantener ZAP en el workflow aislado con datos e identidades sintéticas y alcance del contrato. Añadir cobertura de administración con cuentas efímeras, control de salida y comprobación de rutas alcanzadas antes de acreditar el control. Pasar por una segunda revisión humana y repetir la prueba de regresión por hallazgo. La evidencia de ZAP debe identificar el SHA, el modo, las credenciales sintéticas por rol y el alcance verificado, sin publicar las credenciales. [Documentación de OWASP ZAP](https://www.zaproxy.org/docs/docker/) · [Matriz de pruebas del proyecto](https://github.com/VaivenEnterprise/VaivenApplication-Backend/blob/5be4531/docs/calidad/evaluacion-qa-devsecops-2026-11-28.md#2-trazabilidad-de-las-73-operaciones)

| Campo del hallazgo | Evidencia |
|---|---|
| ID, fecha, SHA, entorno, componente y alcance | Identificar la versión exacta y si la evidencia corresponde a local, CI o staging. |
| Riesgo y criterio de referencia | Impacto, condiciones, severidad y requisito ASVS o política del proyecto. |
| Resultado observado y esperado | Resultado de un caso sintético y procedimiento de verificación defensiva, sin datos sensibles. |
| Dueño, plazo y remediación | PR o ticket, cambios, criterios para aceptar excepciones y fecha de expiración. |
| Cierre | Ejecución de regresión y resultado sobre el SHA candidato, con revisión y riesgo residual. |

## Evidencia para revisión

La base de auditoría de la SPEC-020 está implementada localmente y la prueba del paquete verifica los hashes de la cadena. La restauración con `--trusted-checksums` rechazó un archivo y un manifiesto modificados con Docker simulado. En MongoDB 7 real y aislado, el respaldo local cifrado con una colección sintética se restauró con cero diferencias en cuatro segundos. Ese tiempo solo mide el comando de restauración en el laboratorio. Falta el ensayo offsite y la medición operativa completa de RPO y RTO.

- [ ] **Claves.** Dos réplicas leen datos viejos y nuevos. Se rechaza cifrado alterado y el traslado a otro registro, campo o entorno. El recifrado se puede reanudar y la restauración conserva acceso a claves vigentes.
- [ ] **Sesiones.** Mismo cliente conserva acceso y refresh durante una rotación ordinaria. Se rechaza una clave retirada tras el traslape y se mantiene revocación tras logout.
- [ ] **Logs.** Una petición sintética se correlaciona entre nodos. Las muestras excluyen datos sensibles. Se mide la cobertura, caídas, reintentos y efecto de rotación, con entrega y acuse.
- [ ] **Bitácora.** El usuario de MongoDB de la API solo inserta y lee. Dos réplicas escriben sin duplicar posiciones. La verificación detecta alteración, truncamiento y discrepancia con un ancla independiente.
- [ ] **Respaldos.** Copia local y remota restaurables. Huellas independientes verificadas. Archivo o manifiesto alterados se rechazan antes de escribir. El ensayo documenta RPO/RTO, conteos, índices y consistencia.
- [ ] **Disponibilidad.** Evidencia de recuperación ante pérdida de VM y, si se aprueba un piloto de Atlas, verificación del estado de réplica y límites. Registrar por separado las capacidades de auto-recuperación que se pueden observar.
- [ ] **Autodiagnóstico.** Resultados de SAST/SCA, matriz de roles, escaneo ZAP, remediaciones y revalidación en el SHA a liberar. Registrar exclusiones y aprobación humana.
- [ ] **USD 0.** Inventario de recursos y consumo de cuotas con fecha. Los runners elegidos son estándar. Las nuevas tareas reutilizan cómputo y almacenamiento cuya capacidad y costo marginal se verificaron.

## Qué aportaría evidencia hacia 90–92

La rúbrica original proyecta cerca de 90–92 al sumar gestión de claves, logs centralizados, perímetro, Trusted Launch, redundancia de datos y evaluación externa. El cifrado y la rotación en Go protegen los datos de un volcado sin clave. El colector permite investigar alertas y medir su entrega. Los ensayos de respaldo demuestran recuperación. Las pruebas automatizadas y la revisión cruzada amplían la cobertura. Quedan pendientes residuales de custodia en HSM, WAF de borde, arranque medido, redundancia operativa de datos y evaluación externa independiente. Para asignar puntos a alternativas, el evaluador debe aceptar por escrito el objetivo equivalente y el criterio de cierre. [Sección 7 de la rúbrica](https://github.com/VaivenEnterprise/VaivenApplication-Backend/blob/5be4531/docs/calidad/evaluacion-qa-devsecops-2026-11-28.md#7-plan-priorizado)
