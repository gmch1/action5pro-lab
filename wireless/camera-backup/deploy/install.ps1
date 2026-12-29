# Requires an already authorized root ADB camera and Python 3.
$ErrorActionPreference = 'Stop'
$installer = Join-Path $PSScriptRoot 'push.py'
if (Get-Command py -ErrorAction SilentlyContinue) {
    & py -3 -I -B $installer --adb @args
} else {
    & python -I -B $installer --adb @args
}
exit $LASTEXITCODE
