param(
  [int]$Port = 8080,
  [string]$Distro = "Ubuntu"
)

$ErrorActionPreference = "Stop"

$isAdmin = ([Security.Principal.WindowsPrincipal] [Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole(
  [Security.Principal.WindowsBuiltInRole]::Administrator
)

if (-not $isAdmin) {
  Write-Error "Run this script from an Administrator PowerShell window."
}

$wslIp = (wsl.exe -d $Distro sh -lc "hostname -I | awk '{print `$1}'").Trim()
if (-not $wslIp) {
  Write-Error "Could not detect WSL IP for distro '$Distro'."
}

$lanIp = Get-NetIPAddress -AddressFamily IPv4 |
  Where-Object {
    $_.IPAddress -notlike "127.*" `
      -and $_.IPAddress -notlike "169.254.*" `
      -and $_.IPAddress -notlike "172.*" `
      -and $_.IPAddress -notlike "100.*" `
      -and $_.IPAddress -notlike "192.168.56.*"
  } |
  Select-Object -First 1 -ExpandProperty IPAddress

Write-Host "WSL IP: $wslIp"
if ($lanIp) {
  Write-Host "Windows LAN IP: $lanIp"
}

netsh interface portproxy delete v4tov4 listenaddress=0.0.0.0 listenport=$Port | Out-Null
netsh interface portproxy add v4tov4 listenaddress=0.0.0.0 listenport=$Port connectaddress=$wslIp connectport=$Port | Out-Null

$ruleName = "BitBites Backend $Port"
$existingRule = Get-NetFirewallRule -DisplayName $ruleName -ErrorAction SilentlyContinue
if ($existingRule) {
  Remove-NetFirewallRule -DisplayName $ruleName
}

New-NetFirewallRule `
  -DisplayName $ruleName `
  -Direction Inbound `
  -Action Allow `
  -Protocol TCP `
  -LocalPort $Port `
  -Profile Private | Out-Null

Write-Host
Write-Host "Port forward ready: Windows:$Port -> WSL ${wslIp}:$Port"
if ($lanIp) {
  Write-Host "Phone health check: http://${lanIp}:$Port/api/health"
  Write-Host "Frontend command: EXPO_PUBLIC_API_URL=http://${lanIp}:$Port ./run-frontend.sh"
}
