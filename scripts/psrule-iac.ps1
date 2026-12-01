#requires -Version 7
# Analiza infra/*.bicep con PSRule for Azure (gratuito). Requiere `bicep` en el PATH.
# Puerta: falla si incumple alguna regla de nivel Error del pilar Security
# (equivalente a HIGH/CRITICAL), salvo las supresiones de ps-rule.yaml (riesgo
# aceptado, ver docs/seguridad/iac-riesgos-aceptados.md). Los demas pilares
# (confiabilidad, operacion, rendimiento) se informan como aviso.
param(
    [string]$ModuleVersion = '1.47.0'
)
$ErrorActionPreference = 'Stop'

Set-PSRepository -Name PSGallery -InstallationPolicy Trusted
Install-Module PSRule.Rules.Azure -RequiredVersion $ModuleVersion -Scope CurrentUser -Force -SkipPublisherCheck

# Variables que ha.bicepparam lee del entorno al desplegar (valores ficticios).
$env:VAIVEN_DNS_LABEL = 'vaiven-ci'
$env:VAIVEN_ADMIN_CIDR = '203.0.113.7/32'
$env:VAIVEN_SSH_PUBLIC_KEY = 'ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA ci'

$all = @(Invoke-PSRule -Module PSRule.Rules.Azure -InputPath 'infra/params/*.bicepparam' -Format File -WarningAction SilentlyContinue)
$failed = @($all | Where-Object { $_.Outcome -eq 'Fail' })
Write-Host "Evaluaciones: $($all.Count); incumplidas: $($failed.Count)"
$failed | Select-Object RuleName, Level, TargetName, @{n = 'Pillar'; e = { $_.Tag.'Azure.WAF/pillar' } }, @{n = 'Reason'; e = { ($_.Reason -join '; ') } } |
    Sort-Object Pillar, RuleName | Format-Table -AutoSize -Wrap | Out-String -Width 220 | Write-Host

$blocking = @($failed | Where-Object { $_.Level -eq 'Error' -and $_.Tag.'Azure.WAF/pillar' -eq 'Security' })
$others = @($failed | Where-Object { $_ -notin $blocking })
foreach ($o in ($others | Group-Object RuleName)) { Write-Host "::warning::PSRule (no bloquea) $($o.Name): $($o.Count) recurso(s)" }
Write-Host "Reglas de seguridad de nivel Error incumplidas: $($blocking.Count)"
if ($blocking.Count -gt 0) {
    $blocking | Group-Object RuleName | ForEach-Object { Write-Host "::error::PSRule $($_.Name): $($_.Count) recurso(s)" }
    exit 1
}
