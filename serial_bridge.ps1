# Serial bridge: keeps a COM port open, appends timestamped RX lines to a log,
# and sends any lines appended to a TX file. Lets a WSL shell drive the port.
#   powershell.exe -NoProfile -File serial_bridge.ps1 -Port COM5 -Dir <windows path>
param(
    [string]$Port = "COM5",
    [int]$Baud = 115200,
    [string]$Dir = ".",
    [string]$Eol = "`r`n"
)

$log = Join-Path $Dir "serial.log"
$tx  = Join-Path $Dir "tx.txt"
if (-not (Test-Path $tx)) { New-Item -ItemType File -Path $tx | Out-Null }
$txPos = (Get-Item $tx).Length

function Stamp { (Get-Date).ToString("yyyy-MM-dd HH:mm:ss.fff") }
function Note($m) { Add-Content -Path $log -Value "[$(Stamp)] ### $m" -Encoding UTF8 }

$sp = $null
$buf = ""
$lastRx = Get-Date

while ($true) {
    if ($sp -eq $null -or -not $sp.IsOpen) {
        try {
            $sp = New-Object System.IO.Ports.SerialPort $Port, $Baud, "None", 8, "One"
            $sp.Encoding = [System.Text.Encoding]::GetEncoding(28591)  # latin-1, byte-transparent
            $sp.Open()
            Note "opened $Port @ $Baud"
        } catch {
            Note "open failed: $($_.Exception.Message); retry in 2s"
            Start-Sleep 2
            continue
        }
    }

    try {
        $s = $sp.ReadExisting()
    } catch {
        Note "read error: $($_.Exception.Message)"
        try { $sp.Close() } catch {}
        $sp = $null
        continue
    }

    if ($s) {
        $buf += $s
        $lastRx = Get-Date
        while ($buf.Contains("`n")) {
            $i = $buf.IndexOf("`n")
            $line = $buf.Substring(0, $i).TrimEnd("`r")
            $buf = $buf.Substring($i + 1)
            Add-Content -Path $log -Value "[$(Stamp)] $line" -Encoding UTF8
        }
    } elseif ($buf.Length -gt 0 -and ((Get-Date) - $lastRx).TotalMilliseconds -gt 500) {
        Add-Content -Path $log -Value "[$(Stamp)] $buf" -Encoding UTF8
        $buf = ""
    }

    # send newly appended lines from tx.txt
    $len = (Get-Item $tx).Length
    if ($len -gt $txPos) {
        $fs = [System.IO.File]::Open($tx, 'Open', 'Read', 'ReadWrite')
        $fs.Seek($txPos, 'Begin') | Out-Null
        $sr = New-Object System.IO.StreamReader $fs
        $new = $sr.ReadToEnd()
        $sr.Close()
        $txPos = $len
        foreach ($cmd in ($new -split "`r?`n")) {
            if ($cmd -eq "") { continue }
            if ($cmd -eq "<ENTER>") { $cmd = "" }
            $sp.Write($cmd + $Eol)
            Note "TX: '$cmd'"
        }
    } elseif ($len -lt $txPos) { $txPos = $len }

    Start-Sleep -Milliseconds 50
}
