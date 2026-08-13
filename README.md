# BitBites

Portable Raspberry Pi backup appliance with a Go backend and Expo/React Native frontend.

## Milestone 1: Authentication

This repo now has:

- `backend/`: Go REST API for bootstrap, register, login, current user, and logout.
- `frontend/`: Expo app screens for first-admin registration, login, session restore, and logout.

The first registered user becomes the admin. After that, new users must be created by an authenticated admin.

## Backend

```bash
cd backend
go run ./cmd/bitbites-server
```

Default API URL: `http://localhost:8080`

For phone access, use the computer or Pi LAN IP instead of `localhost`.

Or from the repo root:

```bash
chmod +x *.sh
./install-backend.sh
./run-backend.sh
```

To list possible phone-reachable backend URLs:

```bash
./show-network.sh
```

## Frontend

This app is pinned to Expo SDK 54.

```bash
cd frontend
npm install
npm start
```

Set `EXPO_PUBLIC_API_URL` if the app needs to reach the Pi or another machine:

```bash
EXPO_PUBLIC_API_URL=http://192.168.1.3:8080 npm start
```

Or from the repo root:

```bash
chmod +x *.sh
./install-frontend.sh
./show-network.sh
EXPO_PUBLIC_API_URL=http://192.168.1.3:8080 ./run-frontend.sh
```

When using WSL, install Go and Node.js/npm inside Ubuntu. Windows-installed tools are not always available inside WSL.
When using Expo Go from WSL, `run-frontend.sh` starts Expo in tunnel mode by default. Override with `EXPO_HOST=lan`, `EXPO_HOST=tunnel`, or `EXPO_HOST=localhost`.
The frontend runner clears Metro cache by default. Override with `EXPO_CLEAR_CACHE=0`.

To check the project-local Expo version, run:

```bash
cd frontend
npm run expo:version
```

For a physical phone, do not use `localhost` for `EXPO_PUBLIC_API_URL`; use the computer or Pi LAN IP.
First test the backend from your phone browser, for example `http://192.168.1.3:8080/api/health`.
If the backend runs inside WSL, the `172.*` WSL IP is usually not reachable from your phone. Use a Windows LAN IP with port forwarding, run the backend directly on Windows, or run the backend on the Pi.

To expose the WSL backend to your phone through Windows, open PowerShell as Administrator and run:

```powershell
Set-Location D:\Repos\BitBites
.\scripts\windows\setup-wsl-port-forward.ps1
```

Run that again after WSL restarts because the WSL IP can change.

## Planning

Project tasks, progress notes, bug tracking, and milestone checklists live in `planner/`.
