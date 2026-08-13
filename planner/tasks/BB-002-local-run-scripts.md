# BB-002 Local Install and Run Scripts

Status: `Review`
Type: `Chore`
Priority: `High`
Owner: `Codex`
Milestone: `Milestone 1: Authentication`

## Goal

Add root-level scripts to install and run the backend and frontend locally.

## Checklist

- [x] Add `run-backend.sh`.
- [x] Add `run-frontend.sh`.
- [x] Add `install-backend.sh`.
- [x] Add `install-frontend.sh`.
- [x] Document default ports and environment variables.
- [ ] Execute scripts on a machine with Go and Node/npm installed.

## Acceptance Criteria

- [x] Backend script starts the Go API from `backend/`.
- [x] Frontend script installs dependencies when needed and starts Expo.
- [x] Backend install script downloads Go modules.
- [x] Frontend install script installs npm packages.
- [x] Frontend script supports `EXPO_PUBLIC_API_URL`.
- [ ] Scripts are manually verified locally.

## Bugs / Risks

- Shell scripts require a POSIX-compatible shell such as Git Bash, WSL, Linux, or macOS.

## Comments

- 2026-08-13: Scripts added for local testing.
- 2026-08-13: Added separate frontend and backend install scripts.
