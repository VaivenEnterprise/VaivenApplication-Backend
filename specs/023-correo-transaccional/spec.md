# Spec 023 — Correo transaccional de cuenta

- **Estado** · Implementación autorizada expresamente el 28 de noviembre de 2026. Las decisiones de operación de §6 siguen pendientes.
- **Dueño propuesto** · BE-A, con MO-A para el contrato y BE-B para operaciones.
- **Dependencias** · 002 y 003 para infraestructura y cuenta, 018 para eventos y sesiones, y coordinación con 019 (identidad fuerte) y 021 (baja limpia).

## 1. Objetivo

Permitir que una persona confirme que tiene acceso al correo registrado y que pueda recuperar su contraseña desde el móvil. La confirmación será informativa para conservar las reglas de alta y acceso de POL-12.

## 2. Historias

- **H-01 · P1** Como persona con sesión iniciada, quiero pedir un código y confirmar mi dirección de correo para acreditar que tengo acceso a mi buzón.
- **H-02 · P1** Como persona que olvidó su contraseña, quiero recibir un código en mi correo y elegir una nueva contraseña para recuperar el acceso.
- **H-03 · P1** Como persona que acaba de recuperar su cuenta, quiero cerrar las sesiones anteriores para protegerme frente a accesos de terceros.

## 3. Requisitos

| ID | Requisito |
| --- | --- |
| RF-01 | Una cuenta activa con sesión iniciada puede solicitar un código para el correo registrado. La persona ingresa ese código en la app y consulta su estado de confirmación en su perfil privado. |
| RF-02 | Cuentas nuevas y existentes comienzan sin fecha de confirmación salvo que hayan completado el flujo. Registro, inicio de sesión y permisos de uso conservan su comportamiento. |
| RF-03 | El flujo «Olvidé mi contraseña» acepta un correo y devuelve una respuesta genérica. Solo se envía un código para cuentas activas y elegibles. Una cuenta de baja o administradora queda fuera del autoservicio. |
| RF-04 | Los códigos tienen caducidad y propósito definidos. Un reenvío reemplaza el código previo tras el intervalo permitido. Se valida la cuenta y su correo vigente al confirmar. Solo una confirmación concurrente puede surtir efecto. |
| RF-05 | Confirmar un restablecimiento aplica la política vigente de contraseña, revoca las sesiones previas y exige volver a iniciar sesión. No emite credenciales de sesión ni modifica factores adicionales. |
| RF-06 | Las solicitudes y los intentos de confirmación tienen límites por origen e identidad. Los errores de recuperación usan mensajes genéricos que no identifican cuentas existentes, de baja ni administradoras. |
| RF-07 | Ambos flujos comienzan desactivados hasta contar con configuración válida del correo. La activación se controla por entorno. |

| ID | Requisito no funcional |
| --- | --- |
| RNF-01 | Las respuestas de los flujos de correo y los registros excluyen direcciones, contraseñas, códigos y credenciales de envío. Las respuestas válidas de solicitud de recuperación tienen el mismo estado y cuerpo cualquiera que sea la elegibilidad del correo y no esperan la entrega. |
| RNF-02 | El backend rechaza códigos vencidos, gastados o de otro propósito y conserva la protección ante concurrencia, reinicios y fallos de envío. |
| RNF-03 | Cobertura mínima del 80 % en dominio y casos de uso. Las pruebas locales de correo se ejecutan con un doble sin dependencia de Internet. |

## 4. Criterios de aceptación

- **CA-01** Dada una cuenta activa, al solicitar y confirmar su código vigente, el perfil privado refleja la confirmación y el perfil público conserva su esquema.
- **CA-02** Dadas cuentas existentes o recién registradas, al iniciar sesión sin verificar el correo, conservan el acceso anterior.
- **CA-03** Dados correos válido desconocido, conocido, de baja o administrador, la solicitud tiene el mismo estado y cuerpo. Solo una cuenta activa elegible produce un envío.
- **CA-04** Dados un código vencido, reemplazado, consumido o de otro propósito, la confirmación se rechaza. Con dos confirmaciones concurrentes válidas el cambio ocurre una vez.
- **CA-05** Dada una cuenta con sesiones activas, al restablecer la contraseña, deja de aceptar la contraseña anterior y las sesiones previas. El nuevo inicio de sesión sigue los factores vigentes.
- **CA-06** Dada una falla en el envío, la recuperación conserva su respuesta genérica y la persona puede pedir otro código tras el intervalo. Un límite local o compartido responde sin revelar la elegibilidad.
- **CA-07** Dado un despliegue sin correo configurado y con ambos flujos desactivados, las rutas nuevas quedan indisponibles y el contrato previo conserva su funcionamiento.

## 5. Fuera de alcance

Correo obligatorio para usar VAIVÉN, cambio de dirección, avisos por inicio de sesión, invitaciones, marketing, MFA por correo, recuperación de MFA y aprovisionamiento del proveedor.

## 6. Decisiones pendientes

- [NEEDS CLARIFICATION: confirmar dueño y fecha de habilitación. La 023 amplía la 003 y conserva la exclusión histórica de la 019.]
- [NEEDS CLARIFICATION: confirmar el contrato con el equipo móvil.]
- [NEEDS CLARIFICATION: antes de habilitar SMTP en Azure, aprobar proveedor, costo, tratamiento de destinatarios y el encaje en Art. X y XIII.1–4. Si la solución añade un servicio fuera de Azure o cambia las reglas de operación por MCP, tramitar la enmienda correspondiente según Art. XI.]
