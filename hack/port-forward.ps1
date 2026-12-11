# Expose the Argo CD UI on http://localhost:<Port> and Thanos Query on
# http://localhost:<ThanosPort> (PowerShell version of port-forward.sh).
# Reconnects automatically when argocd-server restarts (e.g. after hack/ui.sh).
# Usage: .\hack\port-forward.ps1 [-Port 8080] [-ThanosPort 9090]
param([int]$Port = 8080, [int]$ThanosPort = 9090)

$ctx = 'thanos-ext'
$b64 = kubectl --context $ctx -n argocd get secret argocd-initial-admin-secret -o jsonpath='{.data.password}'
$password = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($b64))

$thanos = Start-Job -ScriptBlock {
    param($ctx, $p)
    while ($true) { kubectl --context $ctx -n monitoring port-forward svc/thanos-query "${p}:9090" | Out-Null; Start-Sleep -Seconds 2 }
} -ArgumentList $ctx, $ThanosPort

Write-Host "Argo CD UI: http://localhost:$Port   Thanos: http://localhost:$ThanosPort"
Write-Host "User: admin   Password: $password"
Write-Host "(Ctrl+C to stop)"
try {
    while ($true) {
        kubectl --context $ctx -n argocd port-forward svc/argocd-server "${Port}:80"
        Write-Host "port-forward stopped, reconnecting in 2s..."
        Start-Sleep -Seconds 2
    }
} finally {
    Stop-Job $thanos; Remove-Job $thanos
}
