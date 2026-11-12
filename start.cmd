@echo off
rem Fabryka Projektow - uruchomienie (dwuklik lub z cmd). Buduje frontend + backend i otwiera http://127.0.0.1:47810
cd /d "%~dp0"
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0start.ps1"
if errorlevel 1 (
  echo.
  echo Uruchomienie nie powiodlo sie - sprawdz komunikaty powyzej.
  pause
)
