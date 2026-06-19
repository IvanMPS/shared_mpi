# Downloads usbipd-win MSI into the assets folder so it gets embedded in agent.exe.
# Run once before building:
#   .\scripts\fetch_usbipd.ps1
#   go build -o agent.exe .\cmd\main.go
#
# Without this script, agent.exe downloads usbipd-win at runtime on first Admin run.

$Version = '4.4.0'
$URL     = "https://github.com/dorssel/usbipd-win/releases/download/v$Version/usbipd-win_$Version.msi"
$Dest    = Join-Path $PSScriptRoot '..\infrastructure\usbip\assets\usbipd-win.msi'
$Dest    = [System.IO.Path]::GetFullPath($Dest)

Write-Host "Downloading usbipd-win v$Version..."
Write-Host "  URL  : $URL"
Write-Host "  Dest : $Dest"

Invoke-WebRequest -Uri $URL -OutFile $Dest -UseBasicParsing

$size = [math]::Round((Get-Item $Dest).Length / 1MB, 1)
Write-Host "Done - $size MB saved to $Dest"
Write-Host ''
Write-Host 'Now build agent.exe with the MSI embedded:'
Write-Host '  go build -o agent.exe .\cmd\main.go'
