#!/usr/bin/env sh
set -eu

echo "BitBites local network helper"
echo
PORT="${BITBITES_PORT:-8080}"
IS_WSL=0
if [ -r /proc/version ] && grep -qi microsoft /proc/version; then
  IS_WSL=1
fi

if [ "${IS_WSL}" = "1" ]; then
  echo "WSL detected."
  echo
  echo "The WSL IP is usually private to Windows and is often not reachable from your phone."
  echo "Your phone usually needs the Windows LAN IP, plus a Windows port-forward to WSL."
  echo
fi

echo "Addresses visible inside this shell:"

if command -v ip >/dev/null 2>&1; then
  ip -4 addr show scope global | awk -v port="${PORT}" '/inet / { split($2, ip, "/"); print "  http://" ip[1] ":" port }'
elif command -v hostname >/dev/null 2>&1; then
  hostname -I 2>/dev/null | tr ' ' '\n' | awk -v port="${PORT}" 'NF && $1 !~ /^127\\./ { print "  http://" $1 ":" port }'
else
  echo "  Could not detect IP automatically."
fi

BEST_IP=""
if [ "${IS_WSL}" = "1" ] && command -v powershell.exe >/dev/null 2>&1; then
  echo
  echo "Windows LAN candidates:"
  CANDIDATES="$(powershell.exe -NoProfile -Command "Get-NetIPAddress -AddressFamily IPv4 | Where-Object { \$_.IPAddress -notlike '127.*' -and \$_.IPAddress -notlike '169.254.*' -and \$_.IPAddress -notlike '172.*' -and \$_.IPAddress -notlike '100.*' -and \$_.IPAddress -notlike '192.168.56.*' } | Select-Object -ExpandProperty IPAddress" 2>/dev/null | tr -d '\r' || true)"
  if [ -z "${CANDIDATES}" ]; then
    CANDIDATES="$(powershell.exe -NoProfile -Command "Get-NetIPAddress -AddressFamily IPv4 | Where-Object { \$_.IPAddress -notlike '127.*' -and \$_.IPAddress -notlike '169.254.*' -and \$_.IPAddress -notlike '172.*' -and \$_.IPAddress -notlike '100.*' } | Select-Object -ExpandProperty IPAddress" 2>/dev/null | tr -d '\r' || true)"
  fi
  for ip in ${CANDIDATES}; do
    echo "  http://${ip}:${PORT}"
    if [ -z "${BEST_IP}" ]; then
      BEST_IP="${ip}"
    fi
  done
fi

echo
if [ -n "${BEST_IP}" ]; then
  echo "Recommended phone test URL:"
  echo "  http://${BEST_IP}:${PORT}/api/health"
  echo
  echo "Recommended frontend command:"
  echo "  EXPO_PUBLIC_API_URL=http://${BEST_IP}:${PORT} ./run-frontend.sh"
else
  echo "Recommended phone test URL:"
  echo "  http://YOUR_COMPUTER_IP:${PORT}/api/health"
  echo
  echo "Recommended frontend command:"
  echo "  EXPO_PUBLIC_API_URL=http://YOUR_COMPUTER_IP:${PORT} ./run-frontend.sh"
fi

if [ "${IS_WSL}" = "1" ]; then
  echo
  echo "Important:"
  echo "  If the recommended phone test URL does not open, Windows is not forwarding"
  echo "  port ${PORT} to WSL. Run the backend on Windows, run it on the Pi, or add a"
  echo "  Windows port-forward from Windows:${PORT} to the WSL IP:${PORT}."
fi
