# Riesgos aceptados del escaneo de IaC (PSRule for Azure)

Control: job «PSRule for Azure (security gate)» de `iac.yml` (SPEC-20 T052). Herramienta gratuita, módulo `PSRule.Rules.Azure` 1.47.0. Puerta: toda regla de nivel Error del pilar Security que falle bloquea el PR. Las reglas de otros pilares se informan como aviso (`::warning::`).

Alcance: las plantillas que expanden `infra/params/*.bicepparam`. Con los parámetros actuales solo `ha.bicep` genera recursos evaluables; `main` (staging y producción) y `pilot` están vacíos o desactivados por parámetro, y PSRule los marca «sin reglas aplicables» hasta que el inventario se confirme.

| Regla | Recurso | Decisión | Motivo | Revisión |
|---|---|---|---|---|
| `Azure.VNET.PrivateSubnet` | `vaiven-vnet` | Riesgo aceptado | Sin NAT Gateway (costo cero): las VM necesitan salida a internet para apt, Docker y certificados. Mitigación: NSG con reglas de entrada mínimas y API sin estado. | 2027-03-01 |
| `Azure.NSG.LateralTraversal` | `vaiven-nsg` | Riesgo aceptado | Dos VM propias en una subred; SSH solo desde la IP de administración (`adminSourceCidr`, nunca abierta). Mejora: regla de salida que bloquee puertos de administración entre VM. | 2027-03-01 |
| Trusted Launch / Secure Boot | VM ARM | Fuera de alcance de la puerta | Las SKU ARM (`Standard_B2pls_v2`, `Standard_B2pts_v2`) no admiten Trusted Launch en la suscripción actual; `securityType = Standard` está documentado en `ha.bicepparam`. | Al cambiar de SKU |
| SSH por NAT a la IP de administración | LB / NSG | Riesgo aceptado | Acceso de administración restringido a un CIDR /32 comprobado por `scripts/verify-ha-iac.mjs`. | 2027-03-01 |

Avisos que no bloquean (otros pilares): zona de disponibilidad de la IP pública, Azure Monitor Agent, caché del disco del SO, configuración de mantenimiento y VM independiente (sin conjunto de disponibilidad). Se registran como deuda de confiabilidad en `docs/calidad/deuda.md` cuando se decida el presupuesto.

Prueba local (misma versión): `pwsh scripts/psrule-iac.ps1` con `bicep` 0.49.2 en el PATH.

## Azure.KeyVault.Logs — supresión temporal (spec 024, fase 2) — CERRADA en la fase 3

- **Recurso:** el Key Vault de `ha.bicep` (nombre expandido por PSRule: `vaivenkv5f3e65afb63bb`).
- **Motivo:** la fase 2 crea el vault; el workspace de Log Analytics que debe recibir su auditoría (`AuditEvent`) se crea en la fase 3. El módulo `ha-keyvault.bicep` ya trae el diagnóstico (`logAnalyticsWorkspaceId`), desactivado mientras no haya workspace.
- **Cierre:** hecho en la fase 3: `ha.bicep` pasa `observability.outputs.workspaceId` al módulo y la supresión ya no está en `ps-rule.yaml`.
