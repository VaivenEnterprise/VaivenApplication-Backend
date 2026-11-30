# Plan 019 — Identidad fuerte

**Estado:** propuesta para revisión del responsable y BE-A. El borrador de la spec y este plan requieren aprobación conforme al Art. I.

## 1. Entrega y compatibilidad

Publicar primero el contrato de autenticación. Preparar los controles con las banderas de RF-21 apagadas y comprobar el comportamiento de la app actual en ese estado. Activar en staging por separado el enrolamiento, MFA administrativo, reautenticación y avisos. Verificar el enrolamiento y la recuperación administrativa antes de exigir MFA a los administradores. Confirmar con móvil qué flujos interpreta y reintenta antes de activar las banderas correspondientes. La activación en producción requiere aprobación y una reversión ensayada en staging.

## 2. Capas y estado

`internal/auth/domain` define las reglas de factores, recuperación y vida absoluta de sesión. `internal/auth/usecase` consume puertos para el factor, sesiones, bloqueo y avisos. `internal/auth/adapter/mongo` guarda factores, pasos TOTP consumidos, hashes de recuperación y vínculos con las familias de refresh. Redis se reutiliza para los límites y la revocación según los puertos existentes. Los handlers validan el contrato y traducen el resultado. `cmd/admin` prepara el enrolamiento inicial según RF-06.

La vida absoluta se mide desde el inicio de la familia de sesión. La rotación conserva esa fecha. La revocación se aplica a la familia elegida y el objetivo de acceso revocado sigue siendo ≤ 60 s. Los cambios de contraseña y el cierre de sesión invalidan la prueba reciente. Auditar qué datos existen en sesiones anteriores y definir en el contrato la transición para datos incompletos antes de activar RF-15.

## 3. Contrato y decisiones pendientes

El contrato determina las formas y estados para enrolar y activar MFA, completar el segundo paso, recuperar acceso, reautenticar y administrar sesiones. Las rutas sensibles reutilizan el 401 de RF-10 y el alcance se contrasta con las rutas que existan en `develop`. La prueba reciente queda ligada a la familia, dura cinco minutos y exige TOTP para administración. El enrolamiento inicial y el segundo paso de login requieren un mecanismo acotado a ese fin sin permisos administrativos.

- [NEEDS CLARIFICATION: BE-A confirma el modelo de sesión que permite a un administrador sin factor iniciar el enrolamiento, quién puede restablecerlo y cómo se protege ese flujo.]
- [NEEDS CLARIFICATION: aprobar cantidad de códigos de recuperación, niveles y duración del bloqueo, y señal de dispositivo nuevo.]
- [NEEDS CLARIFICATION: confirmar las rutas existentes que cambian correo o contraseña y el tratamiento de familias antiguas sin fecha de inicio.]
- [NEEDS CLARIFICATION: confirmar origen, licencia y versión de la lista local de 100 000 contraseñas, junto con el mecanismo de actualización.]
- [NEEDS CLARIFICATION: coordinar con MO-A y MO-B la ventana de compatibilidad antes de activar las banderas en producción.]

## 4. Cifrado, rotación y concurrencia

Se propone cifrado autenticado con la biblioteca estándar y un identificador de clave junto al valor cifrado. BE-B instala por el canal actual la clave nueva junto con la anterior. Primero se verifica en ambas réplicas la lectura de los dos identificadores. Después, las nuevas escrituras usan la clave nueva y los factores existentes se recifran de forma idempotente, sin devolver ni registrar secretos. La clave anterior se retira después de verificar que todos los factores se leen con la nueva y que la reversión sigue disponible. La ventana, el mecanismo de recifrado y la prueba de reversión se revisan con BE-A y BE-B antes de implementarlos.

Consumir en MongoDB el paso TOTP o el código de recuperación en una escritura condicional. Comprobar que dos réplicas no puedan aceptar el mismo código y que la protección siga activa cuando Redis falle. En los flujos sensibles, exigir la prueba reciente antes de invocar el caso de uso. Los eventos contienen el tipo, el resultado y el identificador de petición según RF-20.

## 5. Pruebas, costos y constitución

Usar la biblioteca estándar, Argon2id, MongoDB, Redis y los corredores de CI existentes. El plan no introduce dependencias ni servicios de pago. Probar concurrencia entre réplicas, expiración, recuperación, degradación de Redis y compatibilidad con todas las banderas apagadas. Medir el p95 en staging contra el mismo conjunto de casos con el control apagado y encendido. Exigir cobertura mínima de 80 % en dominio y casos de uso.

| Artículo | Evidencia prevista |
|---|---|
| I y IV | Aprobación de spec, plan y tareas, contrato previo y regresiones de compatibilidad. |
| II, III y XIV | Estado persistente en MongoDB, puertos existentes y pruebas con dos réplicas. |
| VI y VII | Cifrado, consumo único, logs verificados, límites y pruebas de abuso defensivas. |
| VIII y XIII | Herramientas actuales, staging primero y aprobación antes de producción. |
| XII y XV | Revisión con BE-A, coordinación con móvil y evidencia en la PR. |
